package exchange

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestProductionStageRequiresCertification(t *testing.T) {
	client := NewClient(Config{
		BaseURL: "https://hie.example.go.ke/fhir",
		Stage:   StageProduction,
	})
	_, err := client.SubmitBundle(context.Background(), map[string]any{"resourceType": "Bundle", "type": "transaction"})
	if !errors.Is(err, ErrCertificationRequired) {
		t.Fatalf("expected ErrCertificationRequired, got %v", err)
	}

	// With attestation and CertificationID, production stage is allowed
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-DHA-Stage") != string(StageProduction) || r.Header.Get("X-Facility-MFL") != "13080" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"resourceType":"Bundle","type":"transaction-response"}`))
	}))
	defer srv.Close()

	certified := NewClient(Config{
		BaseURL:               srv.URL + "/",
		Transport:             srv.Client().Transport,
		Stage:                 StageProduction,
		FacilityMFLCode:       "13080",
		CertificationAttested: true,
		CertificationID:       "DHA-CERT-2026-01",
	})
	resp, err := certified.SubmitBundle(context.Background(), map[string]any{"resourceType": "Bundle", "type": "transaction"})
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("expected attested production request to succeed: err=%v resp=%+v", err, resp)
	}
}

func TestAuditRetentionAndRedirectPolicy(t *testing.T) {
	var follow atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { follow.Add(1) }))
	defer target.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", target.URL)
		w.WriteHeader(http.StatusTemporaryRedirect)
		_, _ = w.Write([]byte("synthetic clinical note"))
	}))
	defer origin.Close()
	client := NewClient(Config{BaseURL: origin.URL, AuditCapacity: 2})
	for i := 0; i < 3; i++ {
		resp, err := client.SubmitResource(context.Background(), map[string]any{
			"resourceType": "Observation", "id": "sensitive-id", "note": []any{map[string]any{"text": "synthetic clinical note"}},
		})
		if err == nil || strings.Contains(err.Error(), "clinical note") || resp.RawBody != "synthetic clinical note" {
			t.Fatal("unsafe error handling")
		}
	}
	log := client.AuditLog()
	raw, _ := json.Marshal(log)
	if len(log) != 2 || follow.Load() != 0 || strings.Contains(string(raw), "clinical note") || strings.Contains(string(raw), "sensitive-id") {
		t.Fatal("unsafe transport or audit retention")
	}
}

func TestRetriesIdempotencyAndPHIRedaction(t *testing.T) {
	var calls atomic.Int32
	var mu sync.Mutex
	var seenKeys []string
	var authHeader string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		mu.Lock()
		seenKeys = append(seenKeys, r.Header.Get("X-Idempotency-Key"))
		authHeader = r.Header.Get("Authorization")
		mu.Unlock()
		if n == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"issue":"busy"}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{"resourceType": "OperationOutcome", "status": "accepted"})
	}))
	defer srv.Close()

	client := NewClient(Config{
		BaseURL:        srv.URL,
		Stage:          StageSandbox,
		BearerToken:    "tok-123",
		MaxRetries:     2,
		InitialBackoff: 5 * time.Millisecond,
	})

	patient := map[string]any{
		"resourceType": "Patient",
		"id":           "P10023",
		"name":         []any{map[string]any{"text": "Jane Wanjiku"}},
		"identifier":   []any{map[string]any{"value": "SHA-999"}},
		"birthDate":    "1995-06-10",
		"gender":       "female",
	}

	resp, err := client.SubmitResource(context.Background(), patient)
	if err != nil {
		t.Fatalf("SubmitResource failed: %v", err)
	}
	if resp.StatusCode != 200 || calls.Load() != 2 || authHeader != "Bearer tok-123" {
		t.Fatalf("unexpected retry/auth behavior: status=%d calls=%d auth=%q", resp.StatusCode, calls.Load(), authHeader)
	}
	if len(seenKeys) != 2 || seenKeys[0] == "" || seenKeys[0] != seenKeys[1] {
		t.Fatalf("expected identical non-empty X-Idempotency-Key across retries, got %v", seenKeys)
	}
	if strings.Contains(resp.Audit.RedactedDigest, "Jane Wanjiku") || strings.Contains(resp.Audit.RedactedDigest, "SHA-999") {
		t.Fatalf("audit digest leaked PHI: %s", resp.Audit.RedactedDigest)
	}
	if len(client.AuditLog()) != 1 {
		t.Fatalf("expected 1 audit log entry, got %d", len(client.AuditLog()))
	}
}

func TestNonRetryableAndContextCancelStopsRetries(t *testing.T) {
	// 400 Bad Request must not retry
	var calls atomic.Int32
	srv400 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"bad"}`))
	}))
	defer srv400.Close()

	client400 := NewClient(Config{BaseURL: srv400.URL, MaxRetries: 3, InitialBackoff: time.Millisecond})
	if _, err := client400.SubmitBundle(context.Background(), map[string]any{"resourceType": "Bundle"}); err == nil || calls.Load() != 1 {
		t.Fatalf("expected 1 attempt for 400 error, got calls=%d err=%v", calls.Load(), err)
	}

	// Context cancellation during retry backoff exits immediately instead of looping
	var slowCalls atomic.Int32
	srv503 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		slowCalls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv503.Close()

	clientCancel := NewClient(Config{BaseURL: srv503.URL, MaxRetries: 5, InitialBackoff: 500 * time.Millisecond})
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := clientCancel.SubmitBundle(ctx, map[string]any{"resourceType": "Bundle"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded, got %v", err)
	}
	if time.Since(start) > 250*time.Millisecond || slowCalls.Load() != 1 {
		t.Fatalf("expected immediate exit on cancel after 1 attempt, took %v calls=%d", time.Since(start), slowCalls.Load())
	}
}

func TestCallerIdempotencyKeyAcrossSubmissions(t *testing.T) {
	const key = "rev-08b0315d5ce2405e"
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-Idempotency-Key"); got != key {
			t.Errorf("want replay key %q, got %q", key, got)
		}
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	client := NewClient(Config{BaseURL: srv.URL, InitialBackoff: time.Millisecond})
	bundle := map[string]any{"resourceType": "Bundle"}
	first, err := client.SubmitBundleWithOptions(t.Context(), bundle, SubmissionOptions{IdempotencyKey: key, DisableRetries: true})
	if err == nil || first == nil || first.StatusCode != http.StatusServiceUnavailable || first.Audit.Attempts != 1 {
		t.Fatalf("expected single HTTP 503, got %+v, %v", first, err)
	}
	second, err := client.SubmitBundleWithOptions(t.Context(), bundle, SubmissionOptions{IdempotencyKey: key})
	if err != nil || second.IdempotencyKey != key || second.Audit.IdempotencyKey != "" || calls.Load() != 2 {
		t.Fatalf("expected success with replay key kept out of audit log, got %+v, %v", second, err)
	}
	if resp, err := client.SubmitBundleWithOptions(t.Context(), bundle, SubmissionOptions{IdempotencyKey: "invalid key"}); err == nil || resp != nil || calls.Load() != 2 {
		t.Fatalf("invalid key should fail before network access, got %+v, %v", resp, err)
	}
}

func TestRetryAfterLongerThanAutomaticWaitReturnsStatus(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	client := NewClient(Config{BaseURL: srv.URL, InitialBackoff: time.Millisecond})
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	resp, err := client.SubmitResource(ctx, map[string]any{"resourceType": "Patient"})
	if err == nil || errors.Is(err, context.DeadlineExceeded) || resp == nil || resp.StatusCode != http.StatusTooManyRequests || calls.Load() != 1 {
		t.Fatalf("expected one attempt and the remote status, got %+v, %v (%d calls)", resp, err, calls.Load())
	}
}
