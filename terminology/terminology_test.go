package terminology

import (
	"errors"
	"testing"
)

func TestTerminologyValueSetAndConceptMap(t *testing.T) {
	reg := NewRegistry()

	valid, known := reg.ValidateCodeInValueSet("https://fhir.dha.go.ke/terminology/ValueSet/administrative-gender-vs", "female")
	if !known || !valid {
		t.Fatalf("expected female to be valid in administrative-gender-vs")
	}
	// Version-suffixed ValueSet URLs (e.g. |4.0.1) should still match
	valid, known = reg.ValidateCodeInValueSet("https://fhir.dha.go.ke/terminology/ValueSet/administrative-gender-vs|4.0.1", "male")
	if !known || !valid {
		t.Fatalf("expected version-suffixed ValueSet URL to validate")
	}
	valid, known = reg.ValidateCodeInValueSet("https://fhir.dha.go.ke/terminology/ValueSet/administrative-gender-vs", "F")
	if !known || valid {
		t.Fatalf("expected raw 'F' to fail ValueSet validation before mapping")
	}
	// Unknown external ValueSet returns (true, false)
	valid, known = reg.ValidateCodeInValueSet("https://example.org/ValueSet/external", "ANY")
	if known || !valid {
		t.Fatalf("expected unknown ValueSet to return valid=true, known=false")
	}

	coding, err := reg.Translate("kenya-gender", "F")
	if err != nil || coding.Code != "female" {
		t.Fatalf("expected F -> female, got %+v err=%v", coding, err)
	}

	// Unmapped local diagnosis code must produce explicit ErrUnmappedClinicalCode
	reg.RegisterConceptMap("local-icd10", "local-clinic", "http://hl7.org/fhir/sid/icd-10", map[string]Coding{
		"MAL01": {System: "http://hl7.org/fhir/sid/icd-10", Code: "B50.9", Display: "Plasmodium falciparum malaria, unspecified"},
	})
	if _, err := reg.Translate("local-icd10", "UNDOCUMENTED_DX_99"); !errors.Is(err, ErrUnmappedClinicalCode) {
		t.Fatalf("expected ErrUnmappedClinicalCode, got %v", err)
	}
	if _, err := reg.Translate("nonexistent-map", "X"); !errors.Is(err, ErrUnmappedClinicalCode) {
		t.Fatalf("expected ErrUnmappedClinicalCode for unknown map, got %v", err)
	}
}

func TestDeterministicReverseTranslate(t *testing.T) {
	// Re-registering the same ConceptMap multiple times must always reverse-translate
	// deterministically (preferring exact code match over aliases like "F"/"FEMALE").
	for i := 0; i < 20; i++ {
		reg := NewRegistry()
		localGender, ok := reg.ReverseTranslate("kenya-gender", "female")
		if !ok || localGender != "female" {
			t.Fatalf("iteration %d: expected deterministic reverse 'female', got %q (ok=%v)", i, localGender, ok)
		}
		localClaimType, ok := reg.ReverseTranslate("sha-claim-type", "institutional")
		if !ok || localClaimType != "institutional" {
			t.Fatalf("iteration %d: expected deterministic reverse 'institutional', got %q (ok=%v)", i, localClaimType, ok)
		}
	}

	// Without an exact-name entry, the lexicographically first local key is chosen deterministically.
	reg := NewRegistry()
	reg.RegisterConceptMap("alias-only", "local", "http://example.org", map[string]Coding{
		"Z_CODE": {System: "http://example.org", Code: "TARGET"},
		"A_CODE": {System: "http://example.org", Code: "TARGET"},
	})
	got, ok := reg.ReverseTranslate("alias-only", "TARGET")
	if !ok || got != "A_CODE" {
		t.Fatalf("expected lexicographically smallest key A_CODE, got %q", got)
	}
}
