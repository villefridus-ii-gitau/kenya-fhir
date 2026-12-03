package tests

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/villefridus-ii-gitau/kenya-fhir/engine"
	"github.com/villefridus-ii-gitau/kenya-fhir/mapping"
	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
	"gopkg.in/yaml.v3"
)

func TestAllSixKenyaGuidesEndToEnd(t *testing.T) {
	mappingsDir := filepath.Join("..", "examples", "mappings")
	dataDir := filepath.Join("..", "examples", "data")
	adapter, err := engine.NewAdapter(engine.Config{
		Guide:       profiles.GuideCore,
		MappingsDir: mappingsDir,
	})
	if err != nil {
		t.Fatalf("NewAdapter failed: %v", err)
	}

	loadJSON := func(relPath string) map[string]any {
		t.Helper()
		raw, err := os.ReadFile(relPath)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}

	// 1. Illustrative 4-field mapping produces FHIR resource and surfaces missing Kenya Core fields
	samplePatient := loadJSON(filepath.Join("..", "examples", "sample_patient.json"))
	illRes, err := adapter.ToFHIR("patient_illustrate", samplePatient)
	if err != nil {
		t.Fatal(err)
	}
	if illRes.Validation.Valid {
		t.Fatalf("expected illustrative 4-field mapping to report missing Kenya Core mandatory fields (name.family, name.given, id)")
	}

	// 2. Complete Kenya Core Patient passes validation and reverse-maps cleanly
	coreRes, err := adapter.ToFHIR("patient_mapping", samplePatient)
	if err != nil || !coreRes.Validation.Valid {
		t.Fatalf("expected patient_mapping to pass Kenya Core validation, err=%v issues=%+v", err, coreRes.Validation.Issues)
	}
	roundTrip, err := adapter.FromFHIR("patient_mapping", coreRes.Resource)
	if err != nil || roundTrip["patient_id"] != "P10023" || roundTrip["sha_number"] != "SHA-900123" || roundTrip["full_name"] != "Jane Wanjiku" {
		t.Fatalf("unexpected round-trip output: %+v err=%v", roundTrip, err)
	}

	delete(samplePatient, "sha_number")
	unidentified, err := adapter.ToFHIR("patient_mapping", samplePatient)
	if err != nil || unidentified.Validation.Valid {
		t.Fatal("hospital record ID cannot satisfy the SHA identifier invariant")
	}

	// 3. eClaims (v0.1.0 draft) from examples/data/eclaims_claim.json
	ecRes, err := adapter.ToFHIR("eclaims_claim", loadJSON(filepath.Join(dataDir, "eclaims_claim.json")))
	if err != nil || !ecRes.Validation.Valid {
		t.Fatalf("eclaims_claim failed: err=%v issues=%+v", err, ecRes.Validation.Issues)
	}
	if ecRes.Validation.GuideStatus != profiles.StatusDraft || ecRes.Validation.GuideVersion != "0.1.0" {
		t.Fatalf("expected eClaims draft v0.1.0 metadata, got status=%s ver=%s", ecRes.Validation.GuideStatus, ecRes.Validation.GuideVersion)
	}

	// 4. KPS Condition (v0.1.0 draft) from examples/data/kps_condition.json
	kpsRes, err := adapter.ToFHIR("kps_condition", loadJSON(filepath.Join(dataDir, "kps_condition.json")))
	if err != nil || !kpsRes.Validation.Valid {
		t.Fatalf("kps_condition failed: err=%v issues=%+v", err, kpsRes.Validation.Issues)
	}

	// 5. eRx MedicationRequest (v0.1.0 draft) from examples/data/erx_medication_request.json
	erxRes, err := adapter.ToFHIR("erx_medication_request", loadJSON(filepath.Join(dataDir, "erx_medication_request.json")))
	if err != nil || !erxRes.Validation.Valid {
		t.Fatalf("erx_medication_request failed: err=%v issues=%+v", err, erxRes.Validation.Issues)
	}

	// 6. EMS Incident Encounter (v1.0.0 active) from examples/data/ems_incident_encounter.json
	emsRes, err := adapter.ToFHIR("ems_incident_encounter", loadJSON(filepath.Join(dataDir, "ems_incident_encounter.json")))
	if err != nil || !emsRes.Validation.Valid {
		t.Fatalf("ems_incident_encounter failed: err=%v issues=%+v", err, emsRes.Validation.Issues)
	}

	// 7. NCCP Oncology Claim (v1.0.0 active) from examples/data/nccp_oncology_claim.json
	nccpRes, err := adapter.ToFHIR("nccp_oncology_claim", loadJSON(filepath.Join(dataDir, "nccp_oncology_claim.json")))
	if err != nil || !nccpRes.Validation.Valid {
		t.Fatalf("nccp_oncology_claim failed: err=%v issues=%+v", err, nccpRes.Validation.Issues)
	}

	// 8. Validate static FHIR fixtures in examples/data/
	if vr := adapter.Validate(loadJSON(filepath.Join(dataDir, "valid_patient_fhir.json")), "kenya-core-patient"); !vr.Valid {
		t.Fatalf("valid_patient_fhir.json failed validation: %+v", vr.Issues)
	}
	if vr := adapter.Validate(loadJSON(filepath.Join(dataDir, "invalid_patient_fhir.json")), "kenya-core-patient"); vr.Valid {
		t.Fatalf("invalid_patient_fhir.json unexpectedly passed validation")
	}
	if vr := adapter.Validate(loadJSON(filepath.Join(dataDir, "valid_transaction_bundle.json")), ""); !vr.Valid {
		t.Fatalf("valid_transaction_bundle.json failed validation: %+v", vr.Issues)
	}
}

func TestMappingSpecsConformToSchema(t *testing.T) {
	// Ensure schema file itself is valid JSON and defines expected transforms/guides.
	schemaPath := filepath.Join("..", "examples", "schemas", "mapping-spec.schema.json")
	schemaRaw, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatalf("reading mapping schema: %v", err)
	}
	var schemaDoc map[string]any
	if err := json.Unmarshal(schemaRaw, &schemaDoc); err != nil {
		t.Fatalf("invalid JSON in mapping-spec.schema.json: %v", err)
	}

	allowedGuides := map[string]bool{"core": true, "eclaims": true, "kps": true, "erx": true, "ems": true, "nccp": true}
	allowedTransforms := map[string]bool{
		"": true, "identity": true, "date": true, "datetime": true,
		"lower": true, "upper": true, "trim": true,
		"split_name_given": true, "split_name_family": true,
		"kenya_phone": true, "reference": true,
		"codeable_concept": true, "coding": true, "money_kes": true,
	}
	allowedTopKeys := map[string]bool{
		"name": true, "guide": true, "version": true, "resource": true,
		"profile": true, "id_field": true, "preserve_unmapped": true,
		"defaults": true, "fields": true,
	}

	files, err := filepath.Glob(filepath.Join("..", "examples", "mappings", "*.yaml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no mapping YAML files found: err=%v", err)
	}

	profReg := profiles.NewRegistry()
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var rawMap map[string]any
		if err := yaml.Unmarshal(raw, &rawMap); err != nil {
			t.Fatalf("%s invalid YAML: %v", f, err)
		}
		for k := range rawMap {
			if !allowedTopKeys[k] {
				t.Fatalf("%s contains unknown top-level key %q (not in mapping-spec.schema.json)", f, k)
			}
		}

		spec, err := mapping.ParseMapping(raw)
		if err != nil {
			t.Fatalf("%s ParseMapping failed: %v", f, err)
		}
		if !allowedGuides[string(spec.Guide)] {
			t.Fatalf("%s uses unsupported guide %q", f, spec.Guide)
		}
		targetProfile := spec.Profile
		if targetProfile == "" {
			targetProfile = spec.Resource
		}
		if _, _, err := profReg.ResolveProfile(spec.Guide, spec.Version, targetProfile); err != nil {
			t.Fatalf("%s failed profile resolution: %v", f, err)
		}
		if len(spec.Fields) == 0 {
			t.Fatalf("%s has empty fields", f)
		}
		for fieldName, fm := range spec.Fields {
			rules := fm.Rules()
			if len(rules) == 0 {
				t.Fatalf("%s field %q has neither target nor targets", f, fieldName)
			}
			for _, r := range rules {
				if r.Target == "" {
					t.Fatalf("%s field %q has empty target", f, fieldName)
				}
				if !allowedTransforms[r.Transform] {
					t.Fatalf("%s field %q uses unknown transform %q", f, fieldName, r.Transform)
				}
			}
		}
	}
}
