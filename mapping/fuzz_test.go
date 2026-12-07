package mapping

import (
	"testing"
)

// FuzzParseMapping guards the mapping parsers (the main untrusted-input
// surface: YAML/JSON documents from files and HTTP bodies) against panics
// and against specs that parse but cannot be executed safely.
func FuzzParseMapping(f *testing.F) {
	f.Add([]byte("name: x\nresource: Patient\nfields:\n  a:\n    target: id\n"))
	f.Add([]byte(`{"name":"x","resource":"Patient","fields":{"a":{"target":"id"}}}`))
	f.Add([]byte("name: x\nguide: coree\nresource: Patient\nfields:\n  a:\n    target: identifier[shaNumer].value\n"))
	f.Add([]byte("name: x\nresource: Patient\nfields:\n  a:\n    targte: id\n"))
	f.Add([]byte(""))
	f.Add([]byte("{"))
	f.Fuzz(func(t *testing.T, data []byte) {
		spec, err := ParseMapping(data)
		if err != nil {
			return
		}
		if err := ValidateTransforms(spec); err != nil {
			t.Fatalf("parsed spec fails transform validation: %v", err)
		}
		for fieldName, field := range spec.Fields {
			for _, rule := range field.Rules() {
				if _, err := parsePath(rule.Target); err != nil {
					t.Fatalf("parsed spec field %q target %q does not parse: %v", fieldName, rule.Target, err)
				}
			}
		}
	})
}
