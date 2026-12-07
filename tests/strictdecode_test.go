package tests

import (
	"strings"
	"testing"

	kenyafhir "github.com/villefridus-ii-gitau/kenya-fhir"
	"github.com/villefridus-ii-gitau/kenya-fhir/routes"
	"github.com/villefridus-ii-gitau/kenya-fhir/verify"
)

// Misspelled mapping keys must be parse errors with a suggestion, never
// silently ignored (which could switch guides or drop field mappings).
func TestStrictMappingRejectsMisspelledKeys(t *testing.T) {
	cases := []struct {
		name    string
		mapping string
		want    string // substring expected in the error besides the hint
	}{
		{"guide typo", "name: p\nguid: core\nresource: Patient\nfields:\n  patient_id:\n    target: id\n", "guid"},
		{"fields typo", "name: p\nguide: core\nresource: Patient\nfielfs:\n  patient_id:\n    target: id\n", "fielfs"},
		{"target typo", "name: p\nguide: core\nresource: Patient\nfields:\n  patient_id:\n    targte: id\n", "targte"},
		{"transform typo", "name: p\nguide: core\nresource: Patient\nfields:\n  full_name:\n    target: name[0].text\n    transformm: lower\n", "transformm"},
		{"id_field typo", "name: p\nguide: core\nresource: Patient\nid_filed: patient_id\nfields:\n  patient_id:\n    target: id\n", "id_filed"},
		{"unknown top-level key", "name: p\nguide: core\nresource: Patient\nbanana: yes\nfields:\n  patient_id:\n    target: id\n", ""}, // no close candidate exists, so no hint is expected
	}
	for _, tc := range cases {
		_, err := kenyafhir.ParseMapping([]byte(tc.mapping))
		if err == nil {
			t.Errorf("%s: expected error, got nil", tc.name)
			continue
		}
		if tc.want != "" && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error should name the bad key %q, got: %v", tc.name, tc.want, err)
		}
		if tc.want != "" && !strings.Contains(err.Error(), "did you mean") {
			t.Errorf("%s: expected a suggestion, got: %v", tc.name, err)
		}
	}

	jsonCases := []string{
		`{"name":"p","guide":"core","resource":"Patient","fields":{"patient_id":{"targte":"id"}}}`,
		`{"name":"p","guid":"erx","resource":"Patient","fields":{"patient_id":{"target":"id"}}}`,
		`{"name":"p","name":"q","guide":"core","resource":"Patient","fields":{"patient_id":{"target":"id"}}}`,
	}
	for _, m := range jsonCases {
		if _, err := kenyafhir.ParseMapping([]byte(m)); err == nil {
			t.Errorf("JSON mapping %s: expected error, got nil", m)
		}
	}
}

func TestStrictMappingRejectsTargetlessAndDuplicateFields(t *testing.T) {
	if _, err := kenyafhir.ParseMapping([]byte(`
name: p
guide: core
resource: Patient
fields:
  patient_id: {}
`)); err == nil || !strings.Contains(err.Error(), "no target") {
		t.Errorf("targetless field: got %v", err)
	}

	if _, err := kenyafhir.ParseMapping([]byte(`
name: p
guide: core
resource: Patient
`)); err == nil || !strings.Contains(err.Error(), "no fields") {
		t.Errorf("fieldless mapping: got %v", err)
	}

	// An id_field-only mapping is legitimate: it derives the resource id.
	if _, err := kenyafhir.ParseMapping([]byte(`
name: p
guide: core
resource: Patient
id_field: patient_id
`)); err != nil {
		t.Errorf("id_field-only mapping should parse: %v", err)
	}

	if _, err := kenyafhir.ParseMapping([]byte(`
name: p
guide: core
resource: Patient
fields:
  full_name:
    targets:
      - target: name[0].text
      - target: name[0].text
`)); err == nil || !strings.Contains(err.Error(), "more than once") {
		t.Errorf("duplicate target: got %v", err)
	}
}

// A transform declared at field level must apply to itemized targets that do
// not repeat it, instead of being silently dropped.
func TestFieldLevelTransformInheritedByTargets(t *testing.T) {
	res, err := kenyafhir.Transform([]byte(`
name: p
guide: core
resource: Patient
fields:
  full_name:
    transform: lower
    targets:
      - target: name[0].text
`), map[string]any{"full_name": "JANE WANJIKU"})
	if err != nil {
		t.Fatal(err)
	}
	name, _ := res.Resource["name"].([]any)
	if len(name) != 1 {
		t.Fatalf("unexpected name value: %v", res.Resource["name"])
	}
	if got := name[0].(map[string]any)["text"]; got != "jane wanjiku" {
		t.Fatalf("field-level transform not inherited, got text=%v", got)
	}
}

func TestStrictRoutePackAndSuiteRejectMisspelledKeys(t *testing.T) {
	if _, err := routes.ParseRoutePack([]byte(`
name: p
prefx: /api
routes:
  - id: x
    method: POST
    path: /x
    mode: validate
    guide: core
`)); err == nil || !strings.Contains(err.Error(), "did you mean") {
		t.Errorf("route pack typo: got %v", err)
	}

	if _, err := verify.ParseSuite([]byte(`
name: s
cases:
  - name: c
    route_idd: core.patient.to_fhir
`)); err == nil || !strings.Contains(err.Error(), "did you mean") {
		t.Errorf("verify suite typo: got %v", err)
	}

	if _, err := verify.ParseSuite([]byte(
		`{"name":"s","cases":[{"name":"c","route_id":"x","route_id":"y"}]}`,
	)); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Errorf("verify suite duplicate key: got %v", err)
	}
}
