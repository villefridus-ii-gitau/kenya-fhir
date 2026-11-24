package validation

import (
	"testing"
 "encoding/json"
 "os"
 "sync"

	"github.com/kenya-fhir/kenya-fhir/profiles"
	"github.com/kenya-fhir/kenya-fhir/terminology"
)

func TestValidateKenyaCorePatient(t *testing.T) {
	v := NewValidator(profiles.NewRegistry(), terminology.NewRegistry())

	// Nil and missing resourceType
	if res := v.ValidateResource(profiles.GuideCore, "1.0.0", "", nil); res.Valid || res.Issues[0].Code != "EMPTY_RESOURCE" {
		t.Fatalf("expected EMPTY_RESOURCE for nil, got %+v", res)
	}
	if res := v.ValidateResource(profiles.GuideCore, "1.0.0", "", map[string]any{}); res.Valid || res.Issues[0].Code != "MISSING_RESOURCE_TYPE" {
		t.Fatalf("expected MISSING_RESOURCE_TYPE, got %+v", res)
	}

	// Illustrative 4-field Patient misses mandatory name.family, name.given, id
	incomplete := map[string]any{
		"resourceType": "Patient",
		"meta":         map[string]any{"profile": []any{"https://fhir.dha.go.ke/core/StructureDefinition/kenya-core-patient"}},
		"identifier":   []any{map[string]any{"value": "P10023"}},
		"name":         []any{map[string]any{"text": "Jane Wanjiku"}},
		"gender":       "female",
		"birthDate":    "1995-06-10",
	}
	res := v.ValidateResource(profiles.GuideCore, "1.0.0", "kenya-core-patient", incomplete)
	if res.Valid {
		t.Fatalf("expected incomplete illustrative Patient to fail Kenya Core validation")
	}

	// Complete Kenya Core Patient passes — including multiple HumanNames (each with 1 family name)
	complete := map[string]any{
		"resourceType": "Patient",
		"id":           "P10023",
		"meta":         map[string]any{"profile": []any{"https://fhir.dha.go.ke/core/StructureDefinition/kenya-core-patient"}},
		"identifier": []any{
			map[string]any{"system": "https://fhir.dha.go.ke/fhir/identifier/shanumber", "value": "SHA-900123"},
		},
		"name": []any{
			map[string]any{"text": "Jane Wanjiku", "family": "Wanjiku", "given": []any{"Jane"}},
			map[string]any{"text": "J. Wanjiku", "family": "Wanjiku", "given": []any{"J."}},
		},
		"gender":    "female",
		"birthDate": "1995-06-10",
	}
	okRes := v.ValidateResource(profiles.GuideCore, "1.0.0", "kenya-core-patient", complete)
	if !okRes.Valid {
		t.Fatalf("expected complete Kenya Core Patient with 2 HumanNames to be valid, got issues: %+v", okRes.Issues)
	}

	// Second HumanName missing mandatory family fails parent-scoped cardinality check
	complete["name"] = []any{
		map[string]any{"family": "Wanjiku", "given": []any{"Jane"}},
		map[string]any{"given": []any{"Alias"}},
	}
	if badName := v.ValidateResource(profiles.GuideCore, "1.0.0", "kenya-core-patient", complete); badName.Valid {
		t.Fatalf("expected second HumanName without family to fail")
	}

	// Empty string in required field fails
	complete["name"] = []any{map[string]any{"family": "  ", "given": []any{"Jane"}}}
	if emptyFam := v.ValidateResource(profiles.GuideCore, "1.0.0", "kenya-core-patient", complete); emptyFam.Valid {
		t.Fatalf("expected whitespace-only family to fail")
	}
	complete["name"] = []any{map[string]any{"family": "Wanjiku", "given": []any{"Jane"}}}

	// Invalid calendar date fails (2026-02-30)
	complete["birthDate"] = "2026-02-30"
	if badDate := v.ValidateResource(profiles.GuideCore, "1.0.0", "kenya-core-patient", complete); badDate.Valid {
		t.Fatalf("expected invalid calendar date 2026-02-30 to fail")
	}
	complete["birthDate"] = "1995-06-10"

	// Invalid gender fails ValueSet binding
	complete["gender"] = "F"
	badGender := v.ValidateResource(profiles.GuideCore, "1.0.0", "kenya-core-patient", complete)
	if badGender.Valid {
		t.Fatalf("expected invalid gender 'F' to fail administrative-gender-vs binding")
	}
	complete["gender"] = "female"

	// FHIRPath pat-1: empty contact object fails
	complete["contact"] = []any{map[string]any{}}
	if badContact := v.ValidateResource(profiles.GuideCore, "1.0.0", "kenya-core-patient", complete); badContact.Valid {
		t.Fatalf("expected empty Patient.contact to fail pat-1")
	}
}

func TestValidateReferencesAndBundleRules(t *testing.T) {
	v := NewValidator(profiles.NewRegistry(), terminology.NewRegistry())

	// Malformed Reference fails
	badEnc := map[string]any{
		"resourceType": "Encounter",
		"id":           "ENC-1",
		"meta":         map[string]any{"profile": []any{"https://fhir.dha.go.ke/core/StructureDefinition/kenya-core-encounter"}},
		"status":       "finished",
		"class":        map[string]any{"code": "AMB"},
		"subject":      map[string]any{"reference": "invalid ref with spaces"},
	}
	if res := v.ValidateResource(profiles.GuideCore, "1.0.0", "kenya-core-encounter", badEnc); res.Valid {
		t.Fatalf("expected malformed Reference to fail validation")
	}

	// Invalid Bundle.type
	if res := v.ValidateBundle(profiles.GuideCore, "1.0.0", map[string]any{"resourceType": "Bundle", "type": "bogus"}); res.Valid {
		t.Fatalf("expected invalid Bundle.type to fail")
	}

	// Document Bundle without leading Composition fails
	docBundle := map[string]any{
		"resourceType": "Bundle",
		"type":         "document",
		"entry": []any{
			map[string]any{
				"resource": map[string]any{"resourceType": "Patient", "id": "P1"},
			},
		},
	}
	if res := v.ValidateBundle(profiles.GuideCore, "1.0.0", docBundle); res.Valid {
		t.Fatalf("expected document Bundle without Composition to fail")
	}

	// Message Bundle without leading MessageHeader fails
	msgBundle := map[string]any{
		"resourceType": "Bundle",
		"type":         "message",
		"entry": []any{
			map[string]any{
				"resource": map[string]any{"resourceType": "Patient", "id": "P1"},
			},
		},
	}
	if res := v.ValidateBundle(profiles.GuideCore, "1.0.0", msgBundle); res.Valid {
		t.Fatalf("expected message Bundle without MessageHeader to fail")
	}

	// Unresolved urn:uuid reference inside Bundle fails
	unresolved := map[string]any{
		"resourceType": "Bundle",
		"type":         "transaction",
		"entry": []any{
			map[string]any{
				"fullUrl": "urn:uuid:11111111-1111-1111-1111-111111111111",
				"request": map[string]any{"method": "POST", "url": "Encounter"},
				"resource": map[string]any{
					"resourceType": "Encounter",
					"id":           "E1",
					"status":       "finished",
					"class":        map[string]any{"code": "AMB"},
					"subject":      map[string]any{"reference": "urn:uuid:99999999-9999-9999-9999-999999999999"},
				},
			},
		},
	}
	if res := v.ValidateBundle(profiles.GuideCore, "1.0.0", unresolved); res.Valid {
		t.Fatalf("expected unresolved urn:uuid reference to fail")
	}
}

func TestValidateEClaimsDraftNoticeAndBundle(t *testing.T) {
	v := NewValidator(profiles.NewRegistry(), terminology.NewRegistry())

	bundle := map[string]any{
		"resourceType": "Bundle",
		"type":         "transaction",
		"entry": []any{
			map[string]any{
				"fullUrl": "urn:uuid:11111111-1111-1111-1111-111111111111",
				"request": map[string]any{"method": "POST", "url": "Claim"},
				"resource": map[string]any{
					"resourceType": "Claim",
					"meta":         map[string]any{"profile": []any{"https://fhir.dha.go.ke/claims/StructureDefinition/ke-eclaims-claim"}},
					"status":       "active",
					"type":         map[string]any{"coding": []any{map[string]any{"code": "institutional"}}},
					"use":          "claim",
					"patient":      map[string]any{"reference": "Patient/P10023"},
					"created":      "2026-11-23T09:00:00Z",
					"provider":     map[string]any{"reference": "Organization/KMFL-13080"},
					"priority":     map[string]any{"coding": []any{map[string]any{"code": "normal"}}},
					"insurance":    []any{map[string]any{"sequence": 1, "focal": true, "coverage": map[string]any{"reference": "Coverage/SHA-1"}}},
				},
			},
		},
	}

	res := v.ValidateBundle(profiles.GuideEClaims, "0.1.0", bundle)
	if res.Valid {
		t.Fatal("eClaims must reject a claim missing insurer, referral, and item")
	}
	found := false
	for _, iss := range res.Issues {
		if iss.Code == "REQUIRED_FIELD_MISSING" && iss.Path == "Bundle.entry[0].resource.insurer" { found = true }
	}
	if !found { t.Fatal("missing eClaims insurer was not reported") }
	if res.GuideStatus != profiles.StatusDraft {
		t.Fatalf("expected GuideStatus=draft for eClaims, got %s", res.GuideStatus)
	}
	oo := ToOperationOutcome(res)
	if oo["resourceType"] != "OperationOutcome" {
		t.Fatalf("expected OperationOutcome, got %v", oo["resourceType"])
	}
}

func TestPublishedPatientInvariantAndConcurrentValidation(t *testing.T) {
	raw, err := os.ReadFile("../examples/data/valid_patient_fhir.json")
	if err != nil { t.Fatal(err) }
	var patient map[string]any
	if err = json.Unmarshal(raw,&patient); err!=nil { t.Fatal(err) }
	v:=NewValidator(nil,nil)
	var wg sync.WaitGroup
	for i:=0; i<8; i++ {
		wg.Add(1)
		go func(){ defer wg.Done()
			for j:=0;j<3;j++ { if !v.ValidateResource(profiles.GuideCore,"1.0.0","",patient).Valid { t.Error("published Patient failed") } }
		}()
	}
	wg.Wait()
	patient["identifier"] = []any{map[string]any{"system":"urn:example:local","value":"synthetic"}}
	if v.ValidateResource(profiles.GuideCore,"1.0.0","",patient).Valid { t.Error("missing national identifier system was accepted") }
}

func BenchmarkKenyaCorePatient(b *testing.B) {
	raw,err:=os.ReadFile("../examples/data/valid_patient_fhir.json")
	if err!=nil { b.Fatal(err) }
	var patient map[string]any
	if err=json.Unmarshal(raw,&patient); err!=nil { b.Fatal(err) }
	v:=NewValidator(nil,nil)
	if !v.ValidateResource(profiles.GuideCore,"1.0.0","",patient).Valid { b.Fatal("invalid benchmark fixture") }
	b.ReportAllocs()
	b.ResetTimer()
	for i:=0;i<b.N;i++ { if !v.ValidateResource(profiles.GuideCore,"1.0.0","",patient).Valid { b.Fatal("validation failed") } }
}
