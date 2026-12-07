package mapping

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
	"github.com/villefridus-ii-gitau/kenya-fhir/terminology"
)

func TestReverseMappingKeepsInputIndependent(t *testing.T) {
	spec, err := ParseMapping([]byte(`
name: contact
resource: Patient
profile: kenya-core-patient
preserve_unmapped: true
fields:
  parent:
    target: contact[0]
  parent.name:
    target: name[0].text
`))
	if err != nil {
		t.Fatal(err)
	}
	contact := map[string]any{"gender": "female"}
	identifier := map[string]any{"value": "ID-1"}
	resource := map[string]any{
		"resourceType": "Patient",
		"contact":      []any{contact},
		"identifier":   []any{identifier},
		"name":         []any{map[string]any{"text": "Example Name"}},
	}
	result, err := NewEngine(nil, nil).ReverseTransform(spec, resource)
	if err != nil {
		t.Fatal(err)
	}
	parent := result["parent"].(map[string]any)
	if parent["name"] != "Example Name" || contact["name"] != nil {
		t.Fatalf("contact mapping mutated its input: output=%v, input=%v", parent, contact)
	}
	result["_unmapped_fhir"].(map[string]any)["identifier"].([]any)[0].(map[string]any)["value"] = "changed"
	if identifier["value"] != "ID-1" {
		t.Fatalf("unmapped fields alias their input: %v", identifier)
	}
}

func TestBidirectionalMappingAndSlices(t *testing.T) {
	profReg := profiles.NewRegistry()
	termReg := terminology.NewRegistry()
	eng := NewEngine(profReg, termReg)

	yamlSpec := `
name: patient_mapping
guide: core
resource: Patient
profile: kenya-core-patient
id_field: patient_id
preserve_unmapped: true
fields:
  patient_id:
    target: identifier[shaNumber].value
  full_name:
    targets:
      - target: name[0].text
      - target: name[0].given
        transform: split_name_given
      - target: name[0].family
        transform: split_name_family
  birth_date:
    target: birthDate
    transform: date
  gender:
    target: gender
    concept_map: kenya-gender
`
	spec, err := ParseMapping([]byte(yamlSpec))
	if err != nil {
		t.Fatalf("ParseMapping failed: %v", err)
	}
	eng.RegisterSpec(spec)

	input := map[string]any{
		"patient_id": "P10023",
		"full_name":  "Jane Wanjiku",
		"birth_date": "1995-06-10",
		"gender":     "female",
	}

	fhirRes, err := eng.ToFHIR("patient_mapping", input)
	if err != nil {
		t.Fatalf("ToFHIR failed: %v", err)
	}

	if fhirRes["resourceType"] != "Patient" || fhirRes["id"] != "P10023" {
		t.Fatalf("unexpected resourceType/id: %+v", fhirRes)
	}
	ids := fhirRes["identifier"].([]any)
	firstID := ids[0].(map[string]any)
	if firstID["system"] != "https://fhir.dha.go.ke/fhir/identifier/shanumber" || firstID["value"] != "P10023" {
		t.Fatalf("unexpected shaNumber slice: %+v", firstID)
	}
	names := fhirRes["name"].([]any)
	firstName := names[0].(map[string]any)
	if firstName["family"] != "Wanjiku" || firstName["text"] != "Jane Wanjiku" {
		t.Fatalf("unexpected HumanName: %+v", firstName)
	}

	// Simulate an extra incoming FHIR field (e.g., maritalStatus) and verify preserve_unmapped
	fhirRes["maritalStatus"] = map[string]any{"text": "Married"}
	back, err := eng.FromFHIR("patient_mapping", fhirRes)
	if err != nil {
		t.Fatalf("FromFHIR failed: %v", err)
	}
	if back["patient_id"] != "P10023" || back["gender"] != "female" || back["birth_date"] != "1995-06-10" || back["full_name"] != "Jane Wanjiku" {
		t.Fatalf("unexpected reverse map output: %+v", back)
	}
	unmapped, ok := back["_unmapped_fhir"].(map[string]any)
	if !ok || unmapped["maritalStatus"] == nil {
		t.Fatalf("expected unmapped maritalStatus preserved, got %+v", back)
	}
}

func TestAllTransformsNestedPathsDefaultsAndErrors(t *testing.T) {
	eng := NewEngine(profiles.NewRegistry(), terminology.NewRegistry())

	// JSON spec with all transforms, nested source path, defaults, required, explicit system slice, extension slice
	jsonSpec := `{
		"name": "comprehensive_patient",
		"guide": "core",
		"resource": "Patient",
		"profile": "kenya-core-patient",
		"id_field": "meta_app.id",
		"defaults": {
			"active": true
		},
		"fields": {
			"meta_app.id": {
				"target": "identifier[0].value",
				"system": "https://example.org/id",
				"required": true
			},
			"single_name": {
				"target": "name[0].given",
				"transform": "split_name_given"
			},
			"phone": {
				"target": "telecom[0].value",
				"transform": "kenya_phone"
			},
			"dob": {
				"target": "birthDate",
				"transform": "date"
			},
			"registered_at": {
				"target": "extension[citizenship].valueDateTime",
				"transform": "datetime"
			},
			"ward": {
				"target": "address[0].city",
				"transform": "upper",
				"default": "nairobi"
			},
			"code_cc": {
				"target": "maritalStatus",
				"transform": "codeable_concept",
				"system": "http://terminology.hl7.org/CodeSystem/v3-MaritalStatus"
			},
			"code_c": {
				"target": "communication[0].language.coding[0]",
				"transform": "coding",
				"system": "urn:ietf:bcp:47"
			},
			"org_ref": {
				"target": "managingOrganization",
				"transform": "reference",
				"reference_resource": "Organization"
			},
			"fee": {
				"target": "contained[0].total",
				"transform": "money_kes"
			}
		}
	}`
	spec, err := ParseMapping([]byte(jsonSpec))
	if err != nil {
		t.Fatalf("ParseMapping JSON failed: %v", err)
	}
	eng.RegisterSpec(spec)

	res, err := eng.ToFHIR("comprehensive_patient", map[string]any{
		"meta_app":      map[string]any{"id": "P 99"},
		"single_name":   "Cherono",
		"phone":         "0712 345-678",
		"dob":           "10/06/1995",
		"registered_at": "2026-11-23",
		"code_cc":       "M",
		"code_c":        "sw",
		"org_ref":       "MFL-13080",
		"fee":           2500,
	})
	if err != nil {
		t.Fatalf("ToFHIR comprehensive failed: %v", err)
	}

	if res["id"] != "P-99" || res["active"] != true {
		t.Fatalf("unexpected id/default active: %+v", res)
	}
	if res["birthDate"] != "1995-06-10" {
		t.Fatalf("expected normalized DD/MM/YYYY date, got %v", res["birthDate"])
	}
	given, ok := res["name"].([]any)[0].(map[string]any)["given"].([]any)
	if !ok || len(given) != 1 || given[0] != "Cherono" {
		t.Fatalf("expected single-word split_name_given as []any{\"Cherono\"}, got %#v", res["name"])
	}
	if res["telecom"].([]any)[0].(map[string]any)["value"] != "+254712345678" {
		t.Fatalf("expected +254 phone, got %+v", res["telecom"])
	}
	if res["address"].([]any)[0].(map[string]any)["city"] != "NAIROBI" {
		t.Fatalf("expected default upper NAIROBI, got %+v", res["address"])
	}
	ext := res["extension"].([]any)[0].(map[string]any)
	if ext["url"] != "https://fhir.dha.go.ke/core/StructureDefinition/patient-ethnicity-extension" || ext["valueDateTime"] != "2026-11-23T00:00:00Z" {
		t.Fatalf("unexpected extension slice: %+v", ext)
	}

	// Reverse map verifies nested source field reconstruction and reference/money unwrapping
	back, err := eng.FromFHIR("comprehensive_patient", res)
	if err != nil {
		t.Fatal(err)
	}
	metaApp, ok := back["meta_app"].(map[string]any)
	if !ok || metaApp["id"] != "P 99" {
		t.Fatalf("expected nested meta_app.id restored, got %+v", back)
	}
	if back["org_ref"] != "MFL-13080" || back["code_cc"] != "M" || back["code_c"] != "sw" || fmt.Sprint(back["fee"]) != "2500" {
		t.Fatalf("unexpected reverse transforms: %+v", back)
	}

	// Required field missing returns error
	if _, err := eng.ToFHIR("comprehensive_patient", map[string]any{}); err == nil {
		t.Fatalf("expected error when required field meta_app.id is missing")
	}
}

func TestParseAndLoadDirErrors(t *testing.T) {
	if _, err := ParseMapping([]byte("resource: Patient")); err == nil {
		t.Fatalf("expected missing name error")
	}
	if _, err := ParseMapping([]byte("name: no_target")); err == nil {
		t.Fatalf("expected missing resource/profile error")
	}

	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "valid.yaml"), []byte("name: a\nresource: Patient\nfields:\n  id:\n    target: id\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "ignored.txt"), []byte("ignore"), 0o644)
	eng := NewEngine(nil, nil)
	if err := eng.LoadDir(dir); err != nil {
		t.Fatalf("LoadDir failed: %v", err)
	}
	if len(eng.ListSpecs()) != 1 {
		t.Fatalf("expected 1 loaded spec, got %d", len(eng.ListSpecs()))
	}
}

func TestStructureMapExportAndImport(t *testing.T) {
	profReg := profiles.NewRegistry()
	prof, _, _ := profReg.ResolveProfile(profiles.GuideCore, "1.0.0", "kenya-core-patient")

	spec, err := ParseMapping([]byte(`
name: patient_sm
guide: core
resource: Patient
profile: kenya-core-patient
fields:
  patient_id:
    target: identifier[0].value
  full_name:
    targets:
      - target: name[0].given
        transform: split_name_given
      - target: name[0].family
        transform: split_name_family
  birth_date:
    target: birthDate
    transform: date
`))
	if err != nil {
		t.Fatal(err)
	}

	sm := ExportStructureMap(spec, prof)
	if sm["resourceType"] != "StructureMap" {
		t.Fatalf("expected StructureMap, got %v", sm["resourceType"])
	}
	imported, err := ImportStructureMap(sm)
	if err != nil {
		t.Fatalf("ImportStructureMap failed: %v", err)
	}
	// Multi-target full_name rules are preserved and dateOp maps back to date
	if imported.Name != "patient_sm" || imported.Fields["birth_date"].Transform != "date" {
		t.Fatalf("unexpected imported StructureMap spec: %+v", imported)
	}
	if len(imported.Fields["full_name"].Rules()) != 2 {
		t.Fatalf("expected 2 rules preserved for full_name, got %+v", imported.Fields["full_name"])
	}

	// Imported StructureMap executes cleanly in Mapping Engine
	eng := NewEngine(profReg, terminology.NewRegistry())
	eng.RegisterSpec(imported)
	out, err := eng.ToFHIR("patient_sm", map[string]any{
		"patient_id": "P1",
		"birth_date": "1995-06-10",
		"full_name":  "Jane Wanjiku",
	})
	if err != nil || out["birthDate"] != "1995-06-10" {
		t.Fatalf("executing imported StructureMap failed: err=%v out=%+v", err, out)
	}
}
