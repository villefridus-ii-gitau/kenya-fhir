package exchange

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Zero-value semantics are explicit: MaxRetries 0 means the default of 3
// retries, and DisableRetries is the sentinel for exactly one attempt.
func TestDisableRetriesSentinel(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	bundle := map[string]any{"resourceType": "Bundle"}

	attempts.Store(0)
	client := NewClient(Config{BaseURL: server.URL, DisableRetries: true, InitialBackoff: time.Millisecond})
	if _, err := client.SubmitBundle(context.Background(), bundle); err == nil {
		t.Fatal("expected 503 error")
	}
	if got := attempts.Load(); got != 1 {
		t.Fatalf("DisableRetries client made %d attempts, want exactly 1", got)
	}

	attempts.Store(0)
	client = NewClient(Config{BaseURL: server.URL, InitialBackoff: time.Millisecond})
	if _, err := client.SubmitBundle(context.Background(), bundle); err == nil {
		t.Fatal("expected 503 error")
	}
	if got := attempts.Load(); got != 4 {
		t.Fatalf("default client made %d attempts, want 4 (1 + default 3 retries)", got)
	}

	if err := ValidateConfig(Config{BaseURL: server.URL, DisableRetries: true, MaxRetries: 2}); err == nil || !strings.Contains(err.Error(), "set one or the other") {
		t.Fatalf("contradictory config: got %v", err)
	}
	if err := ValidateConfig(Config{BaseURL: server.URL, DisableRetries: true}); err != nil {
		t.Fatalf("DisableRetries alone should validate: %v", err)
	}
}
