package routes

import "testing"

// FuzzParseRoutePack guards route-pack parsing/validation (untrusted YAML
// and JSON from files and HTTP bodies) against panics.
func FuzzParseRoutePack(f *testing.F) {
	f.Add([]byte("name: p\nroutes:\n  - id: x\n    method: POST\n    path: /x\n    mode: validate\n    guide: core\n"))
	f.Add([]byte(`{"name":"p","routes":[{"id":"x","method":"POST","path":"/x","mode":"validate","guide":"core"}]}`))
	f.Add([]byte(""))
	f.Add([]byte("{"))
	f.Fuzz(func(t *testing.T, data []byte) {
		pack, err := ParseRoutePack(data)
		if err != nil {
			return
		}
		// Validation must never panic on anything the parser accepted.
		_ = ValidatePack(pack, nil)
	})
}
