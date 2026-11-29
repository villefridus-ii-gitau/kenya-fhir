package exchange

import (
	"context"
	"strings"
	"testing"
)

func TestSubmitResourceFailsClosedOnUnsafeConfiguration(t *testing.T) {
	valid := Config{Stage: StageSandbox, BaseURL: "https://hie.example.ke", MaxRetries: 1}
	cases := []struct {
		name   string
		config Config
		want   string
	}{
		{"credentials in URL", Config{Stage: StageSandbox, BaseURL: "https://user:pass@hie.example.ke"}, "invalid exchange base URL"},
		{"query in URL", Config{Stage: StageSandbox, BaseURL: "https://hie.example.ke?token=x"}, "invalid exchange base URL"},
		{"fragment in URL", Config{Stage: StageSandbox, BaseURL: "https://hie.example.ke#x"}, "invalid exchange base URL"},
		{"remote http", Config{Stage: StageSandbox, BaseURL: "http://hie.example.ke"}, "HTTPS outside a loopback sandbox"},
		{"too many retries", Config{Stage: StageSandbox, BaseURL: valid.BaseURL, MaxRetries: 11}, "MaxRetries exceeds 10"},
		{"unknown stage", Config{Stage: "bogus", BaseURL: valid.BaseURL}, "unknown exchange stage"},
		{"negative timeout", Config{Stage: StageSandbox, BaseURL: valid.BaseURL, Timeout: -1}, "timeout must be nonnegative"},
		{"negative audit capacity", Config{Stage: StageSandbox, BaseURL: valid.BaseURL, AuditCapacity: -1}, "AuditCapacity"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := NewClient(tc.config)
			_, err := client.SubmitResource(context.Background(), map[string]any{"resourceType": "Patient"})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestSubmitResourceRejectsInvalidResourceTypeBeforeNetwork(t *testing.T) {
	client := NewClient(Config{Stage: StageSandbox, BaseURL: "https://hie.example.ke"})
	for _, resourceType := range []string{"", "Patient/1", "../Patient", "Patient?x=1", "Patient resource"} {
		_, err := client.SubmitResource(context.Background(), map[string]any{"resourceType": resourceType})
		if err == nil || !strings.Contains(err.Error(), "invalid FHIR resourceType") {
			t.Fatalf("resourceType %q: expected validation error, got %v", resourceType, err)
		}
	}
}
