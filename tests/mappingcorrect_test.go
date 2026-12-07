package tests

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	kenyafhir "github.com/villefridus-ii-gitau/kenya-fhir"
	"github.com/villefridus-ii-gitau/kenya-fhir/mapping"
	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
)

// A misspelled slice name (identifier[shaNumer]) previously produced an
// identifier with no system that also could not be read back.
func TestUnknownSliceRejectedBothDirections(t *testing.T) {
	m := []byte(`
name: p
guide: core
resource: Patient
profile: kenya-core-patient
fields:
  sha:
    target: identifier[shaNumer].value
`)
	_, err := kenyafhir.Transform(m, map[string]any{"sha": "S1"})
	if err == nil || !strings.Contains(err.Error(), "shaNumer") {
		t.Fatalf("forward unknown slice: got %v", err)
	}
	_, err = kenyafhir.FromFHIR(m, map[string]any{"resourceType": "Patient", "identifier": []any{map[string]any{"value": "S1"}}})
	if err == nil || !strings.Contains(err.Error(), "shaNumer") {
		t.Fatalf("reverse unknown slice: got %v", err)
	}
}

// Deep or cyclic values must error instead of escaping as aliased references
// into cached specs or the caller's record.
func TestDeepAndCyclicValuesDoNotAlias(t *testing.T) {
	deep := map[string]any{}
	cur := deep
	for i := 0; i < 80; i++ {
		next := map[string]any{}
		cur["n"] = next
		cur = next
	}
	spec := &mapping.MappingSpec{
		Name: "p", Guide: profiles.GuideCore, Resource: "Patient",
		Fields: map[string]mapping.FieldMapping{"x": {Target: "active"}},
	}
	a := newMisuseAdapter(t)
	if _, err := a.TransformSpec(spec, map[string]any{"x": deep}); err == nil {
		t.Fatal("80-deep identity value: expected depth error")
	}

	cyclic := map[string]any{}
	cyclic["self"] = cyclic
	if _, err := a.TransformSpec(spec, map[string]any{"x": cyclic}); err == nil {
		t.Fatal("cyclic identity value: expected depth error")
	}
}

// Reverse mapping must refuse a different resource type and honour
// required/default like the forward direction.
func TestReverseTypeAndRequiredChecks(t *testing.T) {
	m := []byte(`
name: p
guide: core
resource: Patient
profile: kenya-core-patient
fields:
  g:
    target: gender
    required: true
`)
	if _, err := kenyafhir.FromFHIR(m, map[string]any{"resourceType": "Observation", "gender": "female"}); err == nil {
		t.Error("reverse Observation through Patient mapping: expected error")
	}
	if _, err := kenyafhir.FromFHIR(m, map[string]any{"gender": "female"}); err == nil {
		t.Error("reverse without resourceType: expected error")
	}
	if _, err := kenyafhir.FromFHIR(m, map[string]any{"resourceType": "Patient"}); err == nil || !strings.Contains(err.Error(), "required") {
		t.Errorf("reverse required missing: got %v", err)
	}
	if _, err := kenyafhir.FromFHIR(m, map[string]any{}); err == nil {
		t.Error("reverse empty resource: expected error")
	}

	withDefault := []byte(`
name: p
guide: core
resource: Patient
profile: kenya-core-patient
fields:
  g:
    target: gender
    default: unknown
`)
	out, err := kenyafhir.FromFHIR(withDefault, map[string]any{"resourceType": "Patient"})
	if err != nil {
		t.Fatal(err)
	}
	if out["g"] != "unknown" {
		t.Fatalf("reverse default not applied: %v", out)
	}
}

// Resources built with typed Go containers must reverse fully.
func TestReverseTypedGoContainers(t *testing.T) {
	out, err := kenyafhir.FromFHIR([]byte(`
name: p
guide: core
resource: Patient
profile: kenya-core-patient
fields:
  given_name:
    target: name[0].given
    transform: split_name_given
  sha_number:
    target: identifier[shaNumber].value
  gender:
    target: gender
    concept_map: kenya-gender
`), map[string]any{
		"resourceType": "Patient",
		"name":         []map[string]any{{"given": []string{"Jane", "Mary"}, "family": "Wanjiku"}},
		"identifier":   []map[string]any{{"system": "https://fhir.dha.go.ke/fhir/identifier/shanumber", "value": "SHA-1"}},
		"gender":       "female",
	})
	if err != nil {
		t.Fatal(err)
	}
	if out["given_name"] != "Jane Mary" {
		t.Errorf("given_name = %v, want joined names", out["given_name"])
	}
	if out["sha_number"] != "SHA-1" {
		t.Errorf("sha_number = %v, want SHA-1", out["sha_number"])
	}
	if out["gender"] != "femal" && out["gender"] != "female" {
		t.Errorf("gender = %v", out["gender"])
	}
}

// Case-variant JSON keys in a mapping document are duplicates (encoding/json
// matches struct fields case-insensitively), and duplicate keys in record /
// resource payloads are rejected instead of last-wins.
func TestDuplicateKeysRejected(t *testing.T) {
	if _, err := kenyafhir.ParseMapping([]byte(
		`{"name":"p","guide":"core","resource":"Patient","fields":{"g":{"target":"gender","Target":"birthDate"}}}`,
	)); err == nil {
		t.Error("case-variant duplicate target keys: expected error")
	}
	if _, err := kenyafhir.ParseMapping([]byte(
		`{"name":"p","Name":"q","guide":"core","resource":"Patient","fields":{"g":{"target":"gender"}}}`,
	)); err == nil {
		t.Error("case-variant duplicate name keys: expected error")
	}

	m := []byte(misuseMapping)
	if _, err := kenyafhir.TransformJSON(m, []byte(`{"patient_id":"P1","patient_id":"P2"}`)); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Errorf("duplicate record keys: got %v", err)
	}
	if _, err := kenyafhir.ValidateJSON([]byte(`{"resourceType":"Patient","resourceType":"Observation"}`)); err == nil {
		t.Error("duplicate resourceType keys: expected error")
	}
}

func TestLoadMappingsDirDuplicatesAndNonRegular(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.yaml", "name: dup\nguide: core\nresource: Patient\nfields:\n  x:\n    target: id\n")
	write("b.yaml", "name: dup\nguide: core\nresource: Observation\nfields:\n  x:\n    target: id\n")
	if _, err := mapping.LoadMappingsDir(dir); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("duplicate mapping names: got %v", err)
	}

	dir2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir2, "real.yaml"), []byte("name: r\nguide: core\nresource: Patient\nfields:\n  x:\n    target: id\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir2, "real.yaml"), filepath.Join(dir2, "link.yaml")); err == nil {
		if _, err := mapping.LoadMappingsDir(dir2); err == nil {
			t.Error("symlinked mapping file: expected error")
		}
	}

	if runtime.GOOS != "windows" {
		dir3 := t.TempDir()
		if err := syscall.Mkfifo(filepath.Join(dir3, "pipe.yaml"), 0o600); err == nil {
			done := make(chan error, 1)
			go func() { _, e := mapping.LoadMappingsDir(dir3); done <- e }()
			select {
			case e := <-done:
				if e == nil {
					t.Error("FIFO mapping file: expected error")
				}
			case <-time.After(10 * time.Second):
				t.Error("FIFO mapping file blocked the loader")
			}
		}
	}
}
