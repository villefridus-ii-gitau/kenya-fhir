package validation

import (
	"encoding/json"
	"os"
	"sync"
	"testing"

	"github.com/gofhir/validator/v2/pkg/logger"

	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
	"github.com/villefridus-ii-gitau/kenya-fhir/terminology"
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

func TestExplicitBaseResource(t *testing.T) {
	v := NewValidator(nil, nil)
	base := "http://hl7.org/fhir/StructureDefinition/Patient"
	patient := map[string]any{"resourceType": "Patient", "id": "supporting"}
	baseResult := v.ValidateResource(profiles.GuideERx, "", base, patient)
	if !baseResult.Valid || baseResult.ProfileURL != base {
		t.Fatalf("supporting R4 Patient: %+v", baseResult)
	}
	patient["meta"] = map[string]any{"profile": []any{base}}
	if v.ValidateResource(profiles.GuideCore, "", "", patient).Valid {
		t.Error("an inbound base declaration relaxed Kenya Core Patient constraints")
	}
}

func TestExternalValueSetExpansionIsIsolated(t *testing.T) {
	const terminologyBase = "https://fhir.dha.go.ke/terminology/CodeSystem/"
	const mms = "http://id.who.int/icd/release/11/mms"
	concept := func(system, code string) map[string]any {
		return map[string]any{"coding": []any{map[string]any{"system": system, "code": code}}}
	}
	resource := map[string]any{
		"resourceType": "Condition", "id": "example",
		"meta":               map[string]any{"profile": []any{"https://fhir.dha.go.ke/core/StructureDefinition/kenya-core-condition"}},
		"clinicalStatus":     concept(terminologyBase+"condition-clinical-status-cs", "ACTIVE"),
		"verificationStatus": concept(terminologyBase+"condition-verification-status-cs", "CONFIRMED"),
		"category":           []any{concept(terminologyBase+"condition-category-cs", "ENCOUNTER-DIAGNOSIS")},
		"code":               concept(mms, "3A00"), "subject": map[string]any{"reference": "Patient/example"},
		"encounter": map[string]any{"reference": "Encounter/example"}, "recordedDate": "2026-08-01",
		"onsetDateTime": "2026-08-01", "asserter": map[string]any{"reference": "Practitioner/example"},
	}
	terms := terminology.NewRegistry()
	v := NewValidator(nil, terms)
	check := func(v *Validator, want bool) {
		t.Helper()
		res := v.ValidateResource(profiles.GuideCore, "", "", resource)
		if res.Valid != want {
			t.Fatalf("want valid=%v: %+v", want, res.Issues)
		}
	}
	check(v, false)
	terms.RegisterValueSet(mms, []terminology.Coding{{System: mms, Code: "3A00"}})
	check(v, true)
	check(NewValidator(nil, nil), false)
}

func TestPublishedSnapshots(t *testing.T) {
	v := NewValidator(nil, nil)
	for _, g := range v.profiles.ListGuides() {
		t.Run(string(g.ID), func(t *testing.T) {
			native, err := v.compiled(g, v.profiles.Archive(g.ID)).load()
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range v.profiles.ListProfiles(g.ID) {
				sd := native.Registry().GetByCanonical(p.CanonicalURL, p.Version)
				if sd == nil || sd.Type != p.ResourceType || sd.PackageID != g.PackageName+"#"+g.Version {
					t.Errorf("%s did not resolve in the published package", p.ID)
					continue
				}
				if err := native.Registry().EnsureSnapshot(t.Context(), sd); err != nil || sd.Snapshot == nil || len(sd.Snapshot.Element) == 0 {
					t.Errorf("%s has no usable snapshot: %v", p.ID, err)
				}
			}
		})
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
		if iss.Code == "REQUIRED_FIELD_MISSING" && iss.Path == "Bundle.entry[0].resource.insurer" {
			found = true
		}
	}
	if !found {
		t.Fatal("missing eClaims insurer was not reported")
	}
	if res.GuideStatus != profiles.StatusDraft {
		t.Fatalf("expected GuideStatus=draft for eClaims, got %s", res.GuideStatus)
	}
	oo := ToOperationOutcome(res)
	if oo["resourceType"] != "OperationOutcome" {
		t.Fatalf("expected OperationOutcome, got %v", oo["resourceType"])
	}
}

func TestBundleBaseDeclarationStillRequiresGuideProfile(t *testing.T) {
	v := NewValidatorWithPackageCache(nil, "")
	const base = "http://hl7.org/fhir/StructureDefinition/"
	patient := map[string]any{
		"resourceType": "Patient",
		"id":           "P1",
		"meta":         map[string]any{"profile": []string{base + "Patient|4.0.1"}},
	}
	bundle := map[string]any{
		"resourceType": "Bundle",
		"type":         "collection",
		"entry":        []map[string]any{{"resource": patient, "fullUrl": "https://example.invalid/Patient/P1"}},
	}
	baseReport := v.ValidateResource(profiles.GuideCore, "", base+"Bundle", bundle)
	if !baseReport.Valid {
		t.Fatalf("fixture should pass base R4 validation: %+v", baseReport.Issues)
	}
	report := v.ValidateBundle(profiles.GuideCore, "", bundle)
	for _, issue := range report.Issues {
		if !report.Valid && issue.Code == "REQUIRED_FIELD_MISSING" && issue.Path == "Bundle.entry[0].resource.name" {
			return
		}
	}
	t.Fatalf("expected the national profile's Patient.name requirement, got %+v", report)
}

func TestPublishedPatientInvariantAndConcurrentValidation(t *testing.T) {
	raw, err := os.ReadFile("../examples/data/valid_patient_fhir.json")
	if err != nil {
		t.Fatal(err)
	}
	var patient map[string]any
	if err = json.Unmarshal(raw, &patient); err != nil {
		t.Fatal(err)
	}
	v := NewValidator(nil, nil)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 3; j++ {
				if !v.ValidateResource(profiles.GuideCore, "1.0.0", "", patient).Valid {
					t.Error("published Patient failed")
				}
			}
		}()
	}
	wg.Wait()
	patient["identifier"] = []any{map[string]any{"system": "urn:example:local", "value": "synthetic"}}
	if v.ValidateResource(profiles.GuideCore, "1.0.0", "", patient).Valid {
		t.Error("missing national identifier system was accepted")
	}
}

func TestPinnedCacheAndAmbiguousProfile(t *testing.T) {
	v := NewValidatorWithPackageCache(nil, t.TempDir())
	result := v.ValidateResource(profiles.GuideCore, "", "kenya-core-patient", map[string]any{"resourceType": "Patient"})
	if result.Valid || result.DependencyMode != "pinned-cache" || result.Issues[len(result.Issues)-1].Code != "PACKAGE_UNAVAILABLE" {
		t.Fatalf("missing dependencies: %+v", result)
	}
	result = NewValidatorWithPackageCache(nil, "").ValidateResource(profiles.GuideEMS, "", "", map[string]any{"resourceType": "Observation"})
	if result.Valid || result.Issues[len(result.Issues)-1].Code != "PROFILE_RESOLUTION_ERROR" {
		t.Fatalf("ambiguous EMS Observation: %+v", result)
	}
}

func BenchmarkKenyaCorePatient(b *testing.B) {
	logger.Default().SetLevel(logger.LevelNone)
	raw, err := os.ReadFile("../examples/data/valid_patient_fhir.json")
	if err != nil {
		b.Fatal(err)
	}
	var patient map[string]any
	if err = json.Unmarshal(raw, &patient); err != nil {
		b.Fatal(err)
	}
	v := NewValidator(nil, nil)
	if !v.ValidateResource(profiles.GuideCore, "1.0.0", "", patient).Valid {
		b.Fatal("invalid benchmark fixture")
	}
	b.ReportAllocs()
	for b.Loop() {
		if !v.ValidateResource(profiles.GuideCore, "1.0.0", "", patient).Valid {
			b.Fatal("validation failed")
		}
	}
}
