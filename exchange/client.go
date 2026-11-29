// Package exchange implements secure, idempotent, rate-limited, retryable FHIR R4
// transport for Kenya HIE, SHA, and hospital endpoints with environment stage gating
// and PHI-redacted audit logging.
package exchange

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mwangigitau/kenya-fhir/internal/suggest"
)

// EnvironmentStage tracks DHA / SHA onboarding & certification stage.
type EnvironmentStage string

const (
	StageSandbox       EnvironmentStage = "sandbox"
	StageIntegration   EnvironmentStage = "integration"
	StageCertification EnvironmentStage = "certification"
	StageProduction    EnvironmentStage = "production"
)

// ErrCertificationRequired enforces that generating valid FHIR/eClaims Bundles is distinct
// from being certified to submit live claims to production HIE/SHA endpoints.
var ErrCertificationRequired = errors.New("production HIE/SHA exchange blocked: DHA certification attestation and CertificationID are required")

// Config configures the secure HIE/SHA FHIR exchange client.
type Config struct {
	BaseURL               string
	Stage                 EnvironmentStage
	BearerToken           string
	ClientID              string
	FacilityMFLCode       string
	CertificationAttested bool
	CertificationID       string
	MaxRetries            int
	InitialBackoff        time.Duration
	RequestsPerSecond     float64
	Timeout               time.Duration
	Transport             http.RoundTripper // Optional transport for private CAs or mutual TLS.
	AuditCapacity         int               // Number of recent attempts retained. Defaults to 256.
}

// AuditEntry captures a PHI-redacted audit record for every exchange attempt.
type AuditEntry struct {
	Timestamp      time.Time `json:"timestamp"`
	Method         string    `json:"method"`
	Endpoint       string    `json:"endpoint"`
	Stage          string    `json:"stage"`
	IdempotencyKey string    `json:"idempotency_key"`
	ResourceType   string    `json:"resource_type"`
	StatusCode     int       `json:"status_code"`
	Attempts       int       `json:"attempts"`
	RedactedDigest string    `json:"redacted_digest"`
	Error          string    `json:"error,omitempty"`
}

// ExchangeResponse contains the HTTP response and audit record for a FHIR submission.
type ExchangeResponse struct {
	StatusCode     int            `json:"status_code"`
	Body           map[string]any `json:"body,omitempty"`
	RawBody        string         `json:"raw_body,omitempty"`
	IdempotencyKey string         `json:"idempotency_key"`
	Audit          AuditEntry     `json:"audit"`
}

// Client handles authenticated, idempotent, rate-limited, retryable FHIR exchange with HIE/SHA endpoints.
type Client struct {
	cfg        Config
	cfgErr     error // Configuration mistakes are reported on first use (NewClient has no error return).
	httpClient *http.Client
	mu         sync.Mutex
	lastReqAt  time.Time
	audits     []AuditEntry
	nextAudit  int
	rateSlot   chan struct{}
}

// NewClient initializes an exchange Client with safe defaults. Configuration
// mistakes are remembered and surfaced on the first submission because this
// constructor intentionally cannot return an error.
func NewClient(cfg Config) *Client {
	var cfgErr error
	setErr := func(err error) {
		if cfgErr == nil {
			cfgErr = err
		}
	}
	if cfg.Stage == "" {
		cfg.Stage = StageSandbox
	}
	stages := []string{string(StageSandbox), string(StageIntegration), string(StageCertification), string(StageProduction)}
	if !slices.Contains(stages, string(cfg.Stage)) {
		setErr(fmt.Errorf("unknown exchange stage %q (allowed: %s)%s",
			cfg.Stage, strings.Join(stages, ", "), suggest.Hint(string(cfg.Stage), stages)))
	}
	if cfg.MaxRetries < 0 {
		setErr(fmt.Errorf("MaxRetries must be nonnegative"))
	}
	if cfg.MaxRetries == 0 {
		cfg.MaxRetries = 3
	}
	if cfg.InitialBackoff < 0 {
		setErr(fmt.Errorf("InitialBackoff must be nonnegative"))
	}
	if cfg.InitialBackoff == 0 {
		cfg.InitialBackoff = 150 * time.Millisecond
	}
	if cfg.Timeout < 0 {
		setErr(fmt.Errorf("timeout must be nonnegative"))
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 15 * time.Second
	}
	if cfg.AuditCapacity < 0 {
		setErr(fmt.Errorf("AuditCapacity must be nonnegative"))
	}
	if cfg.AuditCapacity == 0 {
		cfg.AuditCapacity = 256
	}
	if rate := cfg.RequestsPerSecond; rate < 0 || math.IsNaN(rate) || math.IsInf(rate, 0) ||
		(rate > 0 && float64(time.Second)/rate >= float64(math.MaxInt64)) {
		setErr(fmt.Errorf("requests per second must be finite, nonnegative, and representable as a rate interval"))
	}
	return &Client{
		cfg: cfg, cfgErr: cfgErr, rateSlot: make(chan struct{}, 1),
		httpClient: &http.Client{
			Timeout: cfg.Timeout, Transport: cfg.Transport,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Stage returns the environment selected for this transport.
func (c *Client) Stage() EnvironmentStage { return c.cfg.Stage }

// AuditLog returns a copy of all recorded PHI-safe audit entries.
func (c *Client) AuditLog() []AuditEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]AuditEntry, len(c.audits))
	n := copy(out, c.audits[c.nextAudit:])
	copy(out[n:], c.audits[:c.nextAudit])
	return out
}

// SubmitBundle posts a FHIR Bundle (e.g. transaction or eClaims submission) to the configured endpoint.
func (c *Client) SubmitBundle(ctx context.Context, bundle map[string]any) (*ExchangeResponse, error) {
	if bundle["resourceType"] != "Bundle" {
		return nil, fmt.Errorf("expected a Bundle")
	}
	return c.postFHIR(ctx, "", bundle)
}

// SubmitResource posts a single FHIR resource to /{resourceType}.
func (c *Client) SubmitResource(ctx context.Context, resource map[string]any) (*ExchangeResponse, error) {
	rt, _ := resource["resourceType"].(string)
	if !resourceTypeName.MatchString(rt) {
		return nil, fmt.Errorf("invalid FHIR resourceType")
	}
	return c.postFHIR(ctx, "/"+rt, resource)
}

func (c *Client) postFHIR(ctx context.Context, path string, payload map[string]any) (*ExchangeResponse, error) {
	if c.cfg.Stage == StageProduction && (!c.cfg.CertificationAttested || strings.TrimSpace(c.cfg.CertificationID) == "") {
		return nil, ErrCertificationRequired
	}
	if c.cfgErr != nil {
		return nil, c.cfgErr
	}
	base, err := url.Parse(c.cfg.BaseURL)
	if err != nil || base.Hostname() == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" || base.ForceQuery {
		return nil, fmt.Errorf("invalid exchange base URL")
	}
	ip, _ := netip.ParseAddr(base.Hostname())
	local := ip.IsLoopback() || strings.EqualFold(base.Hostname(), "localhost")
	if base.Scheme != "https" && !(base.Scheme == "http" && local && c.cfg.Stage == StageSandbox) {
		return nil, fmt.Errorf("exchange requires HTTPS outside a loopback sandbox")
	}
	if c.cfg.MaxRetries > 10 {
		return nil, fmt.Errorf("MaxRetries exceeds 10")
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	idemKey, err := newIdempotencyKey()
	if err != nil {
		return nil, err
	}
	endpoint := strings.TrimRight(c.cfg.BaseURL, "/") + path
	rt, _ := payload["resourceType"].(string)

	var respStatus int
	var respBody []byte
	var lastErr error
	attempts := 0

retryLoop:
	for attempt := 0; attempt <= c.cfg.MaxRetries; attempt++ {
		attempts = attempt + 1
		// Never carry a previous attempt's response into the audit record.
		respStatus, respBody = 0, nil
		if err := c.waitRateLimit(ctx); err != nil {
			lastErr = err
			break
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
		if err != nil {
			lastErr = err
			break
		}
		req.Header.Set("Content-Type", "application/fhir+json")
		req.Header.Set("Accept", "application/fhir+json")
		req.Header.Set("X-Idempotency-Key", idemKey)
		req.Header.Set("X-DHA-Stage", string(c.cfg.Stage))
		if c.cfg.FacilityMFLCode != "" {
			req.Header.Set("X-Facility-MFL", c.cfg.FacilityMFLCode)
		}
		if c.cfg.BearerToken != "" {
			req.Header.Set("Authorization", "Bearer "+c.cfg.BearerToken)
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = err
		} else {
			respStatus = resp.StatusCode
			const maxResponseBytes = 4 << 20
			respBody, err = io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
			resp.Body.Close()
			if err != nil || len(respBody) > maxResponseBytes {
				respBody = nil
				lastErr = errors.New("incomplete or oversized exchange response")
				break
			}

			if respStatus >= 200 && respStatus < 300 {
				lastErr = nil
				break
			}
			lastErr = fmt.Errorf("exchange HTTP %d", respStatus)
			if !isRetryableStatus(respStatus) {
				break
			}
		}

		if attempt < c.cfg.MaxRetries {
			backoff := c.cfg.InitialBackoff * time.Duration(1<<attempt)
			select {
			case <-ctx.Done():
				lastErr = ctx.Err()
				break retryLoop
			case <-time.After(backoff):
			}
		}
	}

	audit := AuditEntry{
		Timestamp:      time.Now().UTC(),
		Method:         http.MethodPost,
		Endpoint:       base.Scheme + "://" + base.Host,
		Stage:          string(c.cfg.Stage),
		IdempotencyKey: idemKey,
		ResourceType:   auditResourceType(rt),
		StatusCode:     respStatus,
		Attempts:       attempts,
		RedactedDigest: RedactPHISummary(payload),
	}
	if lastErr != nil {
		audit.Error = "exchange request failed"
		if respStatus != 0 {
			audit.Error = fmt.Sprintf("exchange failed (HTTP %d)", respStatus)
		}
	}

	c.mu.Lock()
	if len(c.audits) < c.cfg.AuditCapacity {
		c.audits = append(c.audits, audit)
	} else {
		c.audits[c.nextAudit] = audit
		c.nextAudit = (c.nextAudit + 1) % len(c.audits)
	}
	c.mu.Unlock()

	if lastErr != nil {
		return &ExchangeResponse{
			StatusCode:     respStatus,
			RawBody:        string(respBody),
			IdempotencyKey: idemKey,
			Audit:          audit,
		}, lastErr
	}

	var parsed map[string]any
	_ = json.Unmarshal(respBody, &parsed)

	return &ExchangeResponse{
		StatusCode:     respStatus,
		Body:           parsed,
		RawBody:        string(respBody),
		IdempotencyKey: idemKey,
		Audit:          audit,
	}, nil
}

// RedactPHISummary creates a safe audit summary stripping sensitive patient/clinical identifiers.
func RedactPHISummary(payload map[string]any) string {
	// Do not serialize user-controlled FHIR content into logs.
	rt, _ := payload["resourceType"].(string)
	if rt == "Bundle" {
		entries, _ := payload["entry"].([]any)
		return fmt.Sprintf("Bundle (%d entries)", len(entries))
	}
	return auditResourceType(rt)
}

var resourceTypeName = regexp.MustCompile(`^[A-Z][A-Za-z0-9]{0,63}$`)

func auditResourceType(rt string) string {
	switch rt {
	case "Patient", "Bundle", "Condition", "Claim", "Encounter", "Observation", "MedicationRequest", "Organization", "Practitioner", "ClaimResponse":
		return rt
	default:
		return "Resource"
	}
}

func (c *Client) waitRateLimit(ctx context.Context) error {
	if c.cfg.RequestsPerSecond <= 0 {
		return ctx.Err()
	}
	select {
	case c.rateSlot <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-c.rateSlot }()
	interval := time.Duration(float64(time.Second) / c.cfg.RequestsPerSecond)
	if wait := time.Until(c.lastReqAt.Add(interval)); wait > 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	c.lastReqAt = time.Now()
	return nil
}

func isRetryableStatus(code int) bool {
	return code == http.StatusTooManyRequests || code == http.StatusBadGateway ||
		code == http.StatusServiceUnavailable || code == http.StatusGatewayTimeout
}

// newIdempotencyKey never returns an all-zero fallback: a weak key could
// collapse two distinct submissions into one at the HIE.
func newIdempotencyKey() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generating idempotency key: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}
