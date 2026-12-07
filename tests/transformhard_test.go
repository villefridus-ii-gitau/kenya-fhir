package tests

import (
	"strings"
	"testing"

	kenyafhir "github.com/villefridus-ii-gitau/kenya-fhir"
	"github.com/villefridus-ii-gitau/kenya-fhir/engine"
	"github.com/villefridus-ii-gitau/kenya-fhir/mapping"
)

func transformWith(t *testing.T, rule string, record map[string]any) error {
	t.Helper()
	_, err := kenyafhir.Transform([]byte(`
name: p
guide: core
resource: Patient
fields:
  x:
`+rule+`
`), record)
	return err
}

func TestStringTransformsRejectNonScalars(t *testing.T) {
	if err := transformWith(t, "    target: gender\n    transform: lower", map[string]any{"x": map[string]any{"a": 1}}); err == nil {
		t.Error("lower on a map: expected error, got Go-syntax output")
	}
	var typedNil *string
	if err := transformWith(t, "    target: gender\n    transform: lower", map[string]any{"x": typedNil}); err == nil {
		t.Error("lower on typed nil: expected error")
	}
	if err := transformWith(t, "    target: telecom[0].value\n    transform: kenya_phone", map[string]any{"x": "not-a-phone"}); err == nil {
		t.Error("kenya_phone garbage: expected error")
	}
}

func TestKenyaPhoneAndReferenceCanonicalisation(t *testing.T) {
	res, err := kenyafhir.Transform([]byte(`
name: p
guide: core
resource: Patient
fields:
  phone:
    target: telecom[0].value
    transform: kenya_phone
`), map[string]any{"phone": "+254 (712) 345-678"})
	if err != nil {
		t.Fatal(err)
	}
	telecom := res.Resource["telecom"].([]any)[0].(map[string]any)
	if telecom["value"] != "+254712345678" {
		t.Fatalf("phone = %v", telecom["value"])
	}

	res, err = kenyafhir.Transform([]byte(`
name: p
guide: core
resource: Patient
fields:
  ref:
    target: managingOrganization
    transform: reference
    reference_resource: organization
`), map[string]any{"ref": "ORG-9"})
	if err != nil {
		t.Fatal(err)
	}
	org := res.Resource["managingOrganization"].(map[string]any)
	if org["reference"] != "Organization/ORG-9" {
		t.Fatalf("reference = %v, want canonical Organization/ORG-9", org["reference"])
	}

	if err := transformWith(t, "    target: managingOrganization\n    transform: reference\n    reference_resource: Organization", map[string]any{"x": "../Patient/1"}); err == nil {
		t.Error("traversal reference: expected error")
	}
}

func TestMoneyAndIDHardening(t *testing.T) {
	if err := transformWith(t, "    target: extension[0].valueMoney\n    transform: money_kes", map[string]any{"x": "NaN"}); err == nil {
		t.Error("money_kes NaN: expected error")
	}

	res, err := kenyafhir.Transform([]byte(`
name: p
guide: core
resource: Patient
fields:
  amt:
    target: extension[0].valueMoney
    transform: money_kes
`), map[string]any{"amt": int64(9007199254740993)})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(res.JSON), "9007199254740993") {
		t.Fatalf("big integer money lost precision: %s", res.JSON)
	}

	if err := transformWith(t, "    target: id", map[string]any{"x": map[string]any{"k": "v"}}); err != nil {
		// target id with a map value: the transform itself passes it
		// through; the id_field path is where scalar-ness is enforced.
		_ = err
	}
	_, err = kenyafhir.Transform([]byte(`
name: p
guide: core
resource: Patient
id_field: x
fields:
  y:
    target: gender
`), map[string]any{"x": map[string]any{"k": "v"}, "y": "female"})
	if err == nil {
		t.Error("id_field with map value: expected error")
	}
}

// The right coding (by system) must win over an earlier coding from a
// foreign system that happens to share the code text.
func TestReverseConceptMapSystemMatching(t *testing.T) {
	m := []byte(`
name: p
guide: core
resource: Patient
fields:
  gender_local:
    target: maritalStatus
    transform: codeable_concept
    concept_map: kenya-gender
`)
	out, err := kenyafhir.FromFHIR(m, map[string]any{
		"resourceType": "Patient",
		"maritalStatus": map[string]any{"coding": []any{
			map[string]any{"system": "http://evil.example/cs", "code": "M"},
			map[string]any{"system": "http://hl7.org/fhir/administrative-gender", "code": "female"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if out["gender_local"] != "female" {
		t.Fatalf("reverse picked %v, want female from the matching system", out["gender_local"])
	}
}

func TestBundleIntegrityChecks(t *testing.T) {
	a := newMisuseAdapter(t)
	res := map[string]any{"resourceType": "Patient", "id": "P1", "gender": "female"}

	if _, _, err := a.ComposeBundle(engine.BundleOptions{BundleID: "../evil id"}, []engine.BundleItem{{Resource: res}}); err == nil {
		t.Error("invalid BundleID: expected error")
	}
	if _, _, err := a.ComposeBundle(engine.BundleOptions{}, nil); err == nil {
		t.Error("empty items: expected error")
	}
	if _, _, err := a.ComposeBundle(engine.BundleOptions{FullURLBase: "https://example.org/fhir"}, []engine.BundleItem{{Resource: res}, {Resource: res}}); err == nil {
		t.Error("duplicate fullUrl: expected error")
	}

	bundle, _, err := a.ComposeBundle(engine.BundleOptions{Type: "collection"}, []engine.BundleItem{{Resource: res}})
	if err != nil {
		t.Fatal(err)
	}
	entry := bundle["entry"].([]any)[0].(map[string]any)
	entryRes := entry["resource"].(map[string]any)
	entryRes["gender"] = "MUTATED"
	if res["gender"] != "female" {
		t.Error("bundle aliased the caller's resource map")
	}
}

func TestStructureMapImportFidelity(t *testing.T) {
	sm := map[string]any{
		"resourceType": "StructureMap",
		"name":         "test-map",
		"structure": []map[string]any{
			{"url": "https://fhir.dha.go.ke/core/StructureDefinition/kenya-core-patient", "mode": "target", "alias": "Patient"},
		},
		"group": []map[string]any{
			{"name": "g", "rule": []map[string]any{
				{"name": "r1",
					"source":   []map[string]any{{"element": "full_name"}},
					"target":   []map[string]any{{"element": "name[0].text"}},
					"depends":  nil,
					"rule":     nil,
					"resource": nil},
			}},
		},
	}
	spec, err := mapping.ImportStructureMap(sm)
	if err != nil {
		t.Fatal(err)
	}
	if len(spec.Fields) != 1 {
		t.Fatalf("typed-slice StructureMap import lost fields: %+v", spec.Fields)
	}

	bad := map[string]any{
		"resourceType": "StructureMap",
		"name":         "bad",
		"group": []any{map[string]any{"rule": []any{map[string]any{
			"name":   "r",
			"source": []any{map[string]any{"element": "x"}},
			"target": []any{map[string]any{"element": "gender", "transform": "translate"}},
		}}}},
	}
	if _, err := mapping.ImportStructureMap(bad); err == nil {
		t.Error("unknown imported transform: expected error")
	}

	multi := map[string]any{
		"resourceType": "StructureMap",
		"name":         "multi",
		"group": []any{map[string]any{"rule": []any{map[string]any{
			"name":   "r",
			"source": []any{map[string]any{"element": "x"}},
			"target": []any{map[string]any{"element": "gender"}, map[string]any{"element": "birthDate"}},
		}}}},
	}
	if _, err := mapping.ImportStructureMap(multi); err == nil {
		t.Error("multi-target rule: expected error instead of silent [0]")
	}

	// Export must surface a bogus profile instead of silently dropping the
	// target structure.
	a := newMisuseAdapter(t)
	if _, err := a.RegisterMapping([]byte(`
name: bogusprof
guide: core
resource: Patient
profile: kenya-core-paitent
fields:
  x:
    target: id
`)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ExportStructureMap("bogusprof"); err == nil {
		t.Error("export with bogus profile: expected error")
	}
}
