package mapping

import (
	"encoding/json"
	"sync"
	"testing"
)

var fuzzEngine = sync.OnceValues(func() (*Engine, *MappingSpec) {
	spec, err := ParseMapping([]byte(`
name: fuzz_patient
guide: core
resource: Patient
profile: kenya-core-patient
id_field: patient_id
fields:
  patient_id:
    target: id
  full_name:
    target: name[0].text
  phone:
    target: telecom[0].value
    transform: kenya_phone
  birth_date:
    target: birthDate
    transform: date
  gender:
    target: gender
    concept_map: kenya-gender
  sha_number:
    target: identifier[shaNumber].value
`))
	if err != nil {
		panic(err)
	}
	return NewEngine(nil, nil), spec
})

// FuzzTransformRecord fuzzes arbitrary JSON records/resources through the
// transform engine (the executable counterpart of FuzzParseMapping):
// the engine must never panic on hostile record shapes or values.
func FuzzTransformRecord(f *testing.F) {
	f.Add([]byte(`{"patient_id":"P1","full_name":"Jane Wanjiku","phone":"0712345678","birth_date":"1995-06-10","gender":"F","sha_number":"S1"}`))
	f.Add([]byte(`{"patient_id":123,"phone":["x"],"gender":{"nested":true}}`))
	f.Add([]byte(`{"resourceType":"Patient","id":"P1","gender":"female"}`))
	f.Add([]byte("null"))
	f.Add([]byte("{}"))
	f.Fuzz(func(t *testing.T, data []byte) {
		var record map[string]any
		if err := json.Unmarshal(data, &record); err != nil {
			return
		}
		engine, spec := fuzzEngine()
		_, _ = engine.Transform(spec, record)
		_, _ = engine.ReverseTransform(spec, record)
	})
}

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
