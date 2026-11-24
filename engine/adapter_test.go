package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kenya-fhir/kenya-fhir/exchange"
	"github.com/kenya-fhir/kenya-fhir/profiles"
	"github.com/kenya-fhir/kenya-fhir/sources"
	"github.com/kenya-fhir/kenya-fhir/sources/generic"
)

func TestAdapterModeAAndModeBAndBundleComposition(t *testing.T) {
	gen := generic.NewConnector()
	gen.AddRecords("patients", map[string]any{
		"patient_id": "P10023",
		"full_name":  "Jane Wanjiku",
		"birth_date": "1995-06-10",
		"gender":     "female",
	})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{"resourceType": "Bundle", "type": "transaction-response"})
	}))
	defer srv.Close()

	adapter, err := NewAdapter(Config{
		Guide:           profiles.GuideCore,
		Version:         "1.0.0",
		SourceConnector: gen,
		ExchangeClient:  exchange.NewClient(exchange.Config{BaseURL: srv.URL, Stage: exchange.StageSandbox}),
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = adapter.RegisterMapping([]byte(`
name: patient_mapping
guide: core
resource: Patient
profile: kenya-core-patient
id_field: patient_id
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
`))
	if err != nil {
		t.Fatal(err)
	}

	_, err = adapter.RegisterMapping([]byte(`
name: encounter_mapping
guide: core
resource: Encounter
profile: kenya-core-encounter
id_field: encounter_id
defaults:
  status: finished
  class:
    system: http://terminology.hl7.org/CodeSystem/v3-ActCode
    code: AMB
fields:
  encounter_id:
    target: id
  patient_id:
    target: subject
    transform: reference
    reference_resource: Patient
`))
	if err != nil {
		t.Fatal(err)
	}

	// Mode B: fetch from source and transform
	results, err := adapter.FetchAndTransform(context.Background(), "patient_mapping", "patients", sources.QueryOptions{})
	if err != nil || len(results) != 1 || !results[0].Validation.Valid {
		t.Fatalf("FetchAndTransform failed: err=%v results=%+v", err, results)
	}

	// Compose a transaction Bundle with UUID reference resolution
	bundle, valRes, err := adapter.ComposeBundle(BundleOptions{
		Type:        "transaction",
		UseUUIDs:    true,
		ResolveRefs: true,
	}, []BundleItem{
		{MappingName: "patient_mapping", Record: map[string]any{"patient_id": "P10023", "full_name": "Jane Wanjiku", "birth_date": "1995-06-10", "gender": "female"}},
		{MappingName: "encounter_mapping", Record: map[string]any{"encounter_id": "ENC-1", "patient_id": "P10023"}},
	})
	if err != nil || !valRes.Valid {
		t.Fatalf("ComposeBundle failed: err=%v issues=%+v", err, valRes.Issues)
	}

	entries := bundle["entry"].([]any)
	encRes := entries[1].(map[string]any)["resource"].(map[string]any)
	subjRef := encRes["subject"].(map[string]any)["reference"].(string)
	if subjRef != entries[0].(map[string]any)["fullUrl"] || !strings.HasPrefix(subjRef,"urn:uuid:") {
		t.Fatalf("expected resolved urn:uuid reference, got %q", subjRef)
	}

	// Exchange Bundle
	exResp, err := adapter.ExchangeBundle(context.Background(), bundle)
	if err != nil || exResp.StatusCode != 200 {
		t.Fatalf("ExchangeBundle failed: err=%v resp=%+v", err, exResp)
	}
}

func TestStrictValidationFromFHIRAndUpgradeCheck(t *testing.T) {
	adapter, err := NewAdapter(Config{
		Guide:            profiles.GuideCore,
		Version:          "1.0.0",
		StrictValidation: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = adapter.RegisterMapping([]byte(`
name: minimal_patient
guide: core
resource: Patient
profile: kenya-core-patient
fields:
  patient_id:
    target: identifier[0].value
`))
	if err != nil {
		t.Fatal(err)
	}

	// StrictValidation error must surface the actual error (not CI_BUILD_NOTICE)
	_, err = adapter.ToFHIR("minimal_patient", map[string]any{"patient_id": "P1"})
	if err == nil {
		t.Fatalf("expected StrictValidation error")
	}
	if strings.Contains(err.Error(), "notForPublication") || !strings.Contains(err.Error(), "mandatory") {
		t.Fatalf("expected real validation error message, got: %v", err)
	}

	// FromFHIR supports []byte, string, and map[string]any; rejects unsupported types
	if _, err := adapter.FromFHIR("minimal_patient", `{"resourceType":"Patient","identifier":[{"value":"P1"}]}`); err != nil {
		t.Fatalf("FromFHIR string failed: %v", err)
	}
	if _, err := adapter.FromFHIR("minimal_patient", []byte(`{"resourceType":"Patient","identifier":[{"value":"P1"}]}`)); err != nil {
		t.Fatalf("FromFHIR bytes failed: %v", err)
	}
	if _, err := adapter.FromFHIR("minimal_patient", 12345); err == nil {
		t.Fatalf("expected error on unsupported FromFHIR input type")
	}

	// CheckGuideUpgrade detects newly required elements affecting registered mappings
	impacts := adapter.CheckGuideUpgrade(&profiles.ProfileDefinition{
		ID:           "kenya-core-patient",
		Guide:        profiles.GuideCore,
		ResourceType: "Patient",
		Elements: map[string]profiles.ElementConstraint{
			"Patient.telecom": {Path: "Patient.telecom", Min: 1, Max: "*"},
		},
	})
	if len(impacts) != 1 || impacts[0].MappingName != "minimal_patient" {
		t.Fatalf("expected 1 upgrade impact on minimal_patient, got %+v", impacts)
	}

	// ExportStructureMap + Mode B missing connector/exchange guards
	sm, err := adapter.ExportStructureMap("minimal_patient")
	if err != nil || sm["resourceType"] != "StructureMap" {
		t.Fatalf("ExportStructureMap failed: err=%v sm=%+v", err, sm)
	}
	if _, err := adapter.FetchAndTransform(context.Background(), "minimal_patient", "patients", sources.QueryOptions{}); err == nil {
		t.Fatalf("expected FetchAndTransform error without SourceConnector")
	}
	if _, err := adapter.ExchangeBundle(context.Background(), map[string]any{"resourceType": "Bundle", "type": "collection"}); err == nil {
		t.Fatalf("expected ExchangeBundle error without ExchangeClient")
	}
}
