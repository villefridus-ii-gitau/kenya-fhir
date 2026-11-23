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
	"net/http"
	"strings"
	"sync"
	"time"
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
	httpClient *http.Client
	mu         sync.Mutex
	lastReqAt  time.Time
	audits     []AuditEntry
}

// NewClient initializes an exchange Client with safe defaults.
func NewClient(cfg Config) *Client {
	if cfg.Stage == "" {
		cfg.Stage = StageSandbox
	}
	if cfg.MaxRetries <= 0 {
		cfg.MaxRetries = 3
	}
	if cfg.InitialBackoff <= 0 {
		cfg.InitialBackoff = 150 * time.Millisecond
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 15 * time.Second
	}
	return &Client{
		cfg: cfg,
		httpClient: &http.Client{
			Timeout: cfg.Timeout,
		},
	}
}

// AuditLog returns a copy of all recorded PHI-safe audit entries.
func (c *Client) AuditLog() []AuditEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]AuditEntry, len(c.audits))
	copy(out, c.audits)
	return out
}

// SubmitBundle posts a FHIR Bundle (e.g. transaction or eClaims submission) to the configured endpoint.
func (c *Client) SubmitBundle(ctx context.Context, bundle map[string]any) (*ExchangeResponse, error) {
	return c.postFHIR(ctx, "", bundle)
}

// SubmitResource posts a single FHIR resource to /{resourceType}.
func (c *Client) SubmitResource(ctx context.Context, resource map[string]any) (*ExchangeResponse, error) {
	rt, _ := resource["resourceType"].(string)
	if rt == "" {
		return nil, fmt.Errorf("resource missing resourceType")
	}
	return c.postFHIR(ctx, "/"+rt, resource)
}

func (c *Client) postFHIR(ctx context.Context, path string, payload map[string]any) (*ExchangeResponse, error) {
	if c.cfg.Stage == StageProduction && (!c.cfg.CertificationAttested || c.cfg.CertificationID == "") {
		return nil, ErrCertificationRequired
	}
	if c.cfg.BaseURL == "" {
		return nil, fmt.Errorf("exchange BaseURL is required")
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	idemKey := newIdempotencyKey()
	endpoint := strings.TrimRight(c.cfg.BaseURL, "/") + path
	rt, _ := payload["resourceType"].(string)

	var respStatus int
	var respBody []byte
	var lastErr error
	attempts := 0

retryLoop:
	for attempt := 0; attempt <= c.cfg.MaxRetries; attempt++ {
		attempts = attempt + 1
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
			respBody, _ = io.ReadAll(resp.Body)
			resp.Body.Close()

			if respStatus >= 200 && respStatus < 300 {
				lastErr = nil
				break
			}
			lastErr = fmt.Errorf("exchange HTTP %d: %s", respStatus, string(respBody))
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
		Endpoint:       endpoint,
		Stage:          string(c.cfg.Stage),
		IdempotencyKey: idemKey,
		ResourceType:   rt,
		StatusCode:     respStatus,
		Attempts:       attempts,
		RedactedDigest: RedactPHISummary(payload),
	}
	if lastErr != nil {
		audit.Error = lastErr.Error()
	}

	c.mu.Lock()
	c.audits = append(c.audits, audit)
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
	sensitive := map[string]bool{
		"name": true, "identifier": true, "telecom": true, "address": true, "birthDate": true, "contact": true,
	}
	clone := make(map[string]any)
	for k, v := range payload {
		if sensitive[k] {
			clone[k] = "[REDACTED]"
		} else if k == "entry" {
			if arr, ok := v.([]any); ok {
				clone[k] = fmt.Sprintf("[%d entries]", len(arr))
			}
		} else {
			clone[k] = v
		}
	}
	b, _ := json.Marshal(clone)
	return string(b)
}

func (c *Client) waitRateLimit(ctx context.Context) error {
	if c.cfg.RequestsPerSecond <= 0 {
		return nil
	}
	interval := time.Duration(float64(time.Second) / c.cfg.RequestsPerSecond)
	c.mu.Lock()
	now := time.Now()
	wait := time.Duration(0)
	if !c.lastReqAt.IsZero() {
		elapsed := now.Sub(c.lastReqAt)
		if elapsed < interval {
			wait = interval - elapsed
		}
	}
	c.lastReqAt = now.Add(wait)
	c.mu.Unlock()

	if wait > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
	return nil
}

func isRetryableStatus(code int) bool {
	return code == http.StatusTooManyRequests || code == http.StatusBadGateway ||
		code == http.StatusServiceUnavailable || code == http.StatusGatewayTimeout
}

func newIdempotencyKey() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
