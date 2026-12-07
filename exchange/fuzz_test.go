package exchange

import (
	"encoding/json"
	"testing"
)

// FuzzRedactPHISummary guards the audit redactor (fed arbitrary FHIR
// payloads) against panics.
func FuzzRedactPHISummary(f *testing.F) {
	f.Add([]byte(`{"resourceType":"Patient","id":"123"}`))
	f.Add([]byte(`{"resourceType":"Bundle","entry":[{"resource":{"resourceType":"Patient"}}]}`))
	f.Add([]byte(`{"resourceType":123}`))
	f.Add([]byte("null"))
	f.Fuzz(func(t *testing.T, data []byte) {
		var payload map[string]any
		if err := json.Unmarshal(data, &payload); err != nil {
			return
		}
		_ = RedactPHISummary(payload)
	})
}
