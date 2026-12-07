package strictdecode

import "testing"

type fuzzDoc struct {
	Name  string            `json:"name"`
	Guide string            `json:"guide,omitempty"`
	Items []map[string]any  `json:"items,omitempty"`
	Meta  map[string]string `json:"meta,omitempty"`
}

// FuzzJSONStrictDecode guards strict JSON decoding (duplicate keys,
// unknown fields, malformed input, deep nesting) against panics.
func FuzzJSONStrictDecode(f *testing.F) {
	f.Add([]byte(`{"name":"x"}`))
	f.Add([]byte(`{"name":"x","Name":"y"}`))
	f.Add([]byte(`{"name":"x","unknown":1}`))
	f.Add([]byte(`{"items":[{"a":1},{"a":2,"a":3}]}`))
	f.Add([]byte("not json"))
	f.Add([]byte(""))
	f.Fuzz(func(t *testing.T, data []byte) {
		var doc fuzzDoc
		_ = JSON(data, &doc) // error is fine; panic is not
		var generic map[string]any
		_ = JSON(data, &generic)
		_ = CheckDuplicateKeys(data)
	})
}
