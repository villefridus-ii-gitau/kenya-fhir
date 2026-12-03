package kenyafhir_test

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"testing"

	kenyafhir "github.com/villefridus-ii-gitau/kenya-fhir"
)

const patientMapping = `
name: patient_mapping
guide: core
resource: Patient
profile: kenya-core-patient
id_field: patient_id
fields:
  patient_id:
    target: id
  sha_number:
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

func patientRecord() map[string]any {
	return map[string]any{
		"patient_id": "P10023",
		"sha_number": "SHA-900123",
		"full_name":  "Jane Wanjiku",
		"birth_date": "1995-06-10",
		"gender":     "F",
	}
}

func TestTransformJSONPreservesLargeIdentifier(t *testing.T) {
	mapping := []byte(`
name: patient_id
resource: Patient
profile: kenya-core-patient
id_field: patient_id
`)
	result, err := kenyafhir.TransformJSON(mapping, []byte(`{"patient_id":9007199254740993}`))
	if err != nil {
		t.Fatal(err)
	}
	if id := result.Resource["id"]; id != "9007199254740993" {
		t.Fatalf("got id %v", id)
	}
}

func TestOneShotTransform(t *testing.T) {
	res, err := kenyafhir.Transform([]byte(patientMapping), patientRecord(),
		kenyafhir.WithGuide(kenyafhir.GuideCore), kenyafhir.WithStrictValidation(true))
	if err != nil {
		t.Fatalf("Transform: %v", err)
	}
	if res.Resource["resourceType"] != "Patient" || res.Resource["gender"] != "female" {
		t.Fatalf("unexpected resource: %+v", res.Resource)
	}
	if !res.Validation.Valid {
		t.Fatalf("expected valid resource, issues: %+v", res.Validation.Issues)
	}
	if len(res.JSON) == 0 {
		t.Fatal("expected indented JSON output")
	}
}

func TestOneShotTransformJSON(t *testing.T) {
	raw, err := json.Marshal(patientRecord())
	if err != nil {
		t.Fatal(err)
	}
	res, err := kenyafhir.TransformJSON([]byte(patientMapping), raw)
	if err != nil {
		t.Fatalf("TransformJSON: %v", err)
	}
	if res.Resource["id"] != "P10023" {
		t.Fatalf("unexpected id: %v", res.Resource["id"])
	}
	if _, err := kenyafhir.TransformJSON([]byte(patientMapping), []byte(`{oops`)); err == nil {
		t.Fatal("expected JSON parse error")
	}
}

func TestOneShotFromFHIR(t *testing.T) {
	res, err := kenyafhir.Transform([]byte(patientMapping), patientRecord())
	if err != nil {
		t.Fatal(err)
	}
	data, err := kenyafhir.FromFHIR([]byte(patientMapping), res.Resource)
	if err != nil {
		t.Fatalf("FromFHIR: %v", err)
	}
	if data["full_name"] != "Jane Wanjiku" {
		t.Fatalf("unexpected reverse mapped name: %v", data["full_name"])
	}
}

func TestOneShotValidate(t *testing.T) {
	raw, err := os.ReadFile("examples/data/valid_patient_fhir.json")
	if err != nil {
		t.Fatal(err)
	}
	result, err := kenyafhir.ValidateJSON(raw, kenyafhir.WithGuide(kenyafhir.GuideCore))
	if err != nil {
		t.Fatalf("ValidateJSON: %v", err)
	}
	if !result.Valid {
		t.Fatalf("expected valid resource, got %+v", result.Issues)
	}

	invalid, err := kenyafhir.Validate(map[string]any{"resourceType": "Patient"})
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if invalid.Valid {
		t.Fatal("expected invalid resource to be rejected")
	}
	outcome := kenyafhir.ToOperationOutcome(invalid)
	if outcome["resourceType"] != "OperationOutcome" {
		t.Fatalf("unexpected OperationOutcome: %+v", outcome)
	}
}

func TestOneShotComposeBundle(t *testing.T) {
	res, err := kenyafhir.Transform([]byte(patientMapping), patientRecord())
	if err != nil {
		t.Fatal(err)
	}
	bundle, result, err := kenyafhir.ComposeBundle(
		kenyafhir.BundleOptions{Type: "transaction", UseUUIDs: true},
		[]kenyafhir.BundleItem{{Mapping: []byte(patientMapping), Record: patientRecord(), Method: "POST"}},
	)
	if err != nil {
		t.Fatalf("ComposeBundle: %v", err)
	}
	if bundle["resourceType"] != "Bundle" || len(result.Issues) == 0 && !result.Valid {
		t.Fatalf("unexpected bundle: %+v / %+v", bundle, result)
	}
	_ = res
}

func TestParseMappingRejectsBadInput(t *testing.T) {
	if _, err := kenyafhir.ParseMapping([]byte("not: a: mapping")); err == nil {
		t.Fatal("expected parse error")
	}
	if _, err := kenyafhir.LoadMappingsDir("does-not-exist"); err == nil {
		t.Fatal("expected directory error")
	}
}

func TestConcurrentOneShotCalls(t *testing.T) {
	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			record := patientRecord()
			record["patient_id"] = fmt.Sprintf("P%05d", i)
			res, err := kenyafhir.Transform([]byte(patientMapping), record)
			if err != nil {
				errs <- err
				return
			}
			if res.Resource["id"] != record["patient_id"] {
				errs <- fmt.Errorf("goroutine %d: got id %v", i, res.Resource["id"])
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}
