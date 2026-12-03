package routes

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
)

func TestPredefinedPacksAndValidation(t *testing.T) {
	reg := profiles.NewRegistry()

	all, err := PredefinedPack("all")
	if err != nil {
		t.Fatalf("PredefinedPack(all) failed: %v", err)
	}
	if len(all.Routes) != 13 {
		t.Fatalf("expected 13 predefined routes across 6 guides, got %d", len(all.Routes))
	}
	if err := ValidatePack(all, reg); err != nil {
		t.Fatalf("ValidatePack(all) failed: %v", err)
	}

	for _, name := range []string{"core", "eclaims", "kps", "erx", "ems", "nccp"} {
		p, err := PredefinedPack(name)
		if err != nil || len(p.Routes) == 0 {
			t.Fatalf("PredefinedPack(%s) failed: err=%v p=%+v", name, err, p)
		}
	}

	if _, err := PredefinedPack("unknown-guide"); err == nil {
		t.Fatalf("expected error for unknown predefined pack")
	}

	// Reject duplicate ID, invalid method, invalid guide, invalid profile
	badDup := &RoutePack{
		Name: "dup",
		Routes: []RouteSpec{
			{ID: "r1", Method: "POST", Path: "/a", Mode: ModeToFHIR, Mapping: "m"},
			{ID: "r1", Method: "POST", Path: "/b", Mode: ModeToFHIR, Mapping: "m"},
		},
	}
	if err := ValidatePack(badDup, reg); err == nil {
		t.Fatalf("expected duplicate ID error")
	}

	badMethod := &RoutePack{
		Name:   "bad-method",
		Routes: []RouteSpec{{ID: "r1", Method: "DELETE", Path: "/a", Mode: ModeValidate}},
	}
	if err := ValidatePack(badMethod, reg); err == nil {
		t.Fatalf("expected unsupported method error")
	}

	badGuide := &RoutePack{
		Name:   "bad-guide",
		Routes: []RouteSpec{{ID: "r1", Method: "POST", Path: "/a", Guide: "nonexistent", Mode: ModeValidate}},
	}
	if err := ValidatePack(badGuide, reg); err == nil {
		t.Fatalf("expected unknown guide error")
	}
}

func TestLoadRoutePackYAMLAndSuggestClosestPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "custom.yaml")
	yamlBody := `
name: custom_pack
prefix: /hospital
routes:
  - id: hospital.patients
    method: POST
    path: /patients
    guide: core
    profile: kenya-core-patient
    mapping: patient_mapping
    mode: to-fhir
`
	if err := os.WriteFile(path, []byte(yamlBody), 0o644); err != nil {
		t.Fatal(err)
	}
	pack, err := LoadRoutePackFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidatePack(pack, profiles.NewRegistry()); err != nil {
		t.Fatal(err)
	}
	if JoinPath(pack.Prefix, pack.Routes[0].Path) != "/hospital/patients" {
		t.Fatalf("unexpected joined path: %s", JoinPath(pack.Prefix, pack.Routes[0].Path))
	}

	suggestion := SuggestClosestPath("/v1/core/patints", []string{"/v1/core/patients", "/v1/eclaims/claims"})
	if suggestion != "/v1/core/patients" {
		t.Fatalf("expected suggestion /v1/core/patients, got %q", suggestion)
	}
	if s := SuggestClosestPath("/totally/unrelated/path/that/matches/nothing", []string{"/health"}); s != "" {
		t.Fatalf("expected empty suggestion for distant path, got %q", s)
	}
}
