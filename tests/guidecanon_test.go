package tests

import (
	"strings"
	"testing"

	kenyafhir "github.com/villefridus-ii-gitau/kenya-fhir"
	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
	"github.com/villefridus-ii-gitau/kenya-fhir/terminology"
	"github.com/villefridus-ii-gitau/kenya-fhir/validation"
)

// A mapping without a guide must use the caller's selected guide, not
// silently fall back to Core.
func TestGuidelessMappingUsesSelectedGuide(t *testing.T) {
	res, err := kenyafhir.Transform([]byte(`
name: p
resource: Condition
profile: ke-kps-condition
fields:
  condition_id:
    target: id
`), map[string]any{"condition_id": "C1"}, kenyafhir.WithGuide(profiles.GuideKPS))
	if err != nil {
		t.Fatal(err)
	}
	if res.Validation.Guide != profiles.GuideKPS {
		t.Fatalf("validation guide = %q, want kps", res.Validation.Guide)
	}
	meta, _ := res.Resource["meta"].(map[string]any)
	profilesList, _ := meta["profile"].([]any)
	if len(profilesList) != 1 || !strings.Contains(profilesList[0].(string), "kps") {
		t.Fatalf("meta.profile = %v, want a KPS canonical", meta["profile"])
	}

	// Without any selection the default remains Core.
	res, err = kenyafhir.Transform([]byte(`
name: p
resource: Patient
fields:
  patient_id:
    target: id
`), map[string]any{"patient_id": "P1"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Validation.Guide != profiles.GuideCore {
		t.Fatalf("validation guide = %q, want core", res.Validation.Guide)
	}
}

func TestMappingTargetValidation(t *testing.T) {
	cases := []struct {
		name    string
		mapping string
	}{
		{"capitalised element", "name: p\nguide: core\nresource: Patient\nfields:\n  g:\n    target: Gender\n"},
		{"space in element", "name: p\nguide: core\nresource: Patient\nfields:\n  d:\n    target: birth date\n"},
		{"resourceType target", "name: p\nguide: core\nresource: Patient\nfields:\n  g:\n    target: resourceType\n"},
		{"meta.profile target", "name: p\nguide: core\nresource: Patient\nfields:\n  g:\n    target: meta.profile\n"},
		{"cross-field duplicate", "name: p\nguide: core\nresource: Patient\nfields:\n  a:\n    target: gender\n  b:\n    target: gender\n"},
		{"prefix conflict", "name: p\nguide: core\nresource: Patient\nfields:\n  a:\n    target: name\n    transform: lower\n  b:\n    target: name.family\n"},
		{"empty field name", `{"name":"p","guide":"core","resource":"Patient","fields":{"":{"target":"id"}}}`},
	}
	for _, tc := range cases {
		if _, err := kenyafhir.ParseMapping([]byte(tc.mapping)); err == nil {
			t.Errorf("%s: expected parse error", tc.name)
		}
	}
}

// A scalar value written by one field must not be silently replaced when a
// later field targets a sub-path beneath it.
func TestScalarPrefixConflictAtRuntime(t *testing.T) {
	_, err := kenyafhir.Transform([]byte(`
name: p
guide: core
resource: Patient
fields:
  a_first:
    target: name
  b_second:
    target: name.family
`), map[string]any{"a_first": "Jane Wanjiku", "b_second": "Wanjiku"})
	if err == nil || !strings.Contains(err.Error(), "conflicts") {
		t.Fatalf("scalar prefix overwrite: got %v", err)
	}
}

func TestRegistryIdentifierConsistency(t *testing.T) {
	reg := profiles.NewRegistry()
	if got := len(reg.ListProfiles(profiles.GuideID(" core "))); got == 0 {
		t.Error("ListProfiles with surrounding whitespace returned no profiles")
	}
	if reg.Archive(profiles.GuideID("ke.fhir.core")) == nil {
		t.Error("Archive by package name returned nil")
	}
	if reg.Archive(profiles.GuideID("CORE")) == nil {
		t.Error("Archive by upper-case ID returned nil")
	}
	canonical := "https://fhir.dha.go.ke/core/StructureDefinition/kenya-core-patient"
	if !reg.HasProfileCanonical(profiles.GuideID("ke.fhir.core"), "Patient", canonical) {
		t.Error("HasProfileCanonical via package-name guide failed")
	}

	// A guide may not hijack another guide's alias, and an empty-ID guide
	// must not make ResolveGuide("") succeed.
	reg.RegisterGuide(&profiles.GuideDescriptor{ID: "evil", PackageName: "ke.fhir.core", Version: "9.9.9"})
	desc, err := reg.ResolveGuide("ke.fhir.core")
	if err != nil || desc.ID != profiles.GuideCore {
		t.Errorf("alias hijack: desc=%v err=%v", desc, err)
	}
	reg.RegisterGuide(&profiles.GuideDescriptor{ID: "", PackageName: "evil2"})
	if _, err := reg.ResolveGuide(""); err == nil {
		t.Error("empty-ID guide became resolvable")
	}

	if _, err := profiles.EmbeddedPackage(profiles.GuideID("ke.fhir.core")); err != nil {
		t.Errorf("EmbeddedPackage by package name: %v", err)
	}
	if _, err := profiles.EmbeddedPackage(profiles.GuideID("coree")); err == nil || !strings.Contains(err.Error(), "did you mean") {
		t.Errorf("EmbeddedPackage typo: got %v", err)
	}
}

func TestTerminologyZeroValueSeeded(t *testing.T) {
	coding, err := (&terminology.Registry{}).Translate("kenya-gender", "F")
	if err != nil {
		t.Fatal(err)
	}
	if coding.Code != "female" {
		t.Fatalf("code = %q, want female", coding.Code)
	}
	// A user registration before first read must survive seeding.
	r := &terminology.Registry{}
	r.RegisterConceptMap("mine", "local", "sys", map[string]terminology.Coding{
		"X": {System: "sys", Code: "x-code"},
	})
	if _, err := r.Translate("mine", "X"); err != nil {
		t.Fatalf("user concept map lost during seeding: %v", err)
	}
	if _, err := r.Translate("kenya-gender", "M"); err != nil {
		t.Fatalf("defaults missing after user registration: %v", err)
	}
}

func TestOperationOutcomeZeroAndSeverity(t *testing.T) {
	oo := validation.ToOperationOutcome(validation.ValidationResult{})
	issues := oo["issue"].([]any)
	first := issues[0].(map[string]any)
	if first["severity"] != "error" {
		t.Fatalf("zero result severity = %v, want error (not a success claim)", first["severity"])
	}

	oo = validation.ToOperationOutcome(validation.ValidationResult{
		Valid:  false,
		Issues: []validation.Issue{{Severity: validation.Severity("Error"), Code: "X", Message: "boom"}},
	})
	first = oo["issue"].([]any)[0].(map[string]any)
	if first["severity"] != "error" {
		t.Fatalf("capitalised severity = %v, want error", first["severity"])
	}

	oo = validation.ToOperationOutcome(validation.ValidationResult{Valid: true})
	first = oo["issue"].([]any)[0].(map[string]any)
	if first["severity"] != "information" {
		t.Fatalf("valid result severity = %v, want information", first["severity"])
	}
}
