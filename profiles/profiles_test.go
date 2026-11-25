package profiles

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildTestPackageTGZ(t *testing.T, pkgJSON, indexJSON string, extraFiles map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	writeTar := func(name, body string) {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	writeTar("package/package.json", pkgJSON)
	if indexJSON != "" {
		writeTar("package/.index.json", indexJSON)
	}
	for name, body := range extraFiles {
		writeTar(name, body)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestRegistryHasAllSixGuides(t *testing.T) {
	reg := NewRegistry()
	guides := reg.ListGuides()
	if len(guides) != 6 {
		t.Fatalf("expected 6 DHA guides, got %d", len(guides))
	}

	expected := map[GuideID]struct {
		pkg    string
		ver    string
		status PublicationStatus
		alias  string
	}{
		GuideCore:    {"ke.fhir.core", "1.0.0", StatusActive, "fhir.kenyaCore"},
		GuideEClaims: {"ke.fhir.eclaims", "0.1.0", StatusDraft, "fhir.kenyaClaimsIG"},
		GuideKPS:     {"ke.fhir.patient-summary", "0.1.0", StatusDraft, "ke.fhir.kps"},
		GuideERx:     {"ke.fhir.eprescription", "0.1.0", StatusDraft, "ke.fhir.erx"},
		GuideEMS:     {"fhir.kenyaEmergencyIG", "1.0.0", StatusActive, "ke.fhir.ems"},
		GuideNCCP:    {"ke.fhir.nccp", "1.0.0", StatusActive, "nccp-oncology"},
	}

	counts := map[GuideID]int{GuideCore: 32, GuideEClaims: 22, GuideKPS: 19, GuideERx: 9, GuideEMS: 21, GuideNCCP: 36}
	for _, g := range guides {
		var count int
		for _, profile := range reg.ListProfiles(g.ID) {
			if profile.Kind == "resource" {
				count++
			}
		}
		if count != counts[g.ID] {
			t.Errorf("%s has %d resource profiles, want %d", g.ID, count, counts[g.ID])
		}
		hash := sha256.Sum256(reg.Archive(g.ID).Bytes())
		if hex.EncodeToString(hash[:]) != g.SHA256 {
			t.Errorf("%s archive digest differs from descriptor", g.ID)
		}
		exp, ok := expected[g.ID]
		if !ok {
			t.Fatalf("unexpected guide ID %q", g.ID)
		}
		if g.PackageName != exp.pkg || g.Version != exp.ver || g.Status != exp.status {
			t.Fatalf("guide %s mismatch: got (%s, %s, %s), want (%s, %s, %s)",
				g.ID, g.PackageName, g.Version, g.Status, exp.pkg, exp.ver, exp.status)
		}
		resolved, err := reg.ResolveGuide(exp.alias)
		if err != nil || resolved.ID != g.ID {
			t.Fatalf("alias %q failed to resolve to %s: err=%v resolved=%+v", exp.alias, g.ID, err, resolved)
		}
		if len(reg.IssuesForGuide(g.ID)) == 0 {
			t.Fatalf("expected CI_BUILD_ARTIFACT issue recorded for %s", g.ID)
		}
	}

	// Verify Kenya Core Patient extension URLs and slices
	prof, cg, err := reg.ResolveProfile(GuideCore, "1.0.0", "kenya-core-patient")
	if err != nil {
		t.Fatalf("ResolveProfile failed: %v", err)
	}
	if cg.PackageName != "ke.fhir.core" || prof.CanonicalURL != "https://fhir.dha.go.ke/core/StructureDefinition/kenya-core-patient" {
		t.Fatalf("unexpected profile: %+v", prof)
	}
	if prof.Extensions["citizenship"] != "https://fhir.dha.go.ke/core/StructureDefinition/patient-ethnicity-extension" {
		t.Fatalf("unexpected citizenship extension URL: %s", prof.Extensions["citizenship"])
	}
	if prof.Extensions["personWithDisability"] != "https://fhir.dha.go.ke/core/StructureDefinition/person-with-disability-extension" {
		t.Fatalf("unexpected personWithDisability extension URL: %s", prof.Extensions["personWithDisability"])
	}

	// Verify eClaims non-Patient profiles do not inherit Patient.identifier slices
	claimProf, _, err := reg.ResolveProfile(GuideEClaims, "0.1.0", "ke-eclaims-claim")
	if err != nil {
		t.Fatal(err)
	}
	if len(claimProf.Slices) != 0 {
		t.Fatalf("expected ke-eclaims-claim to have no Patient slices, got %+v", claimProf.Slices)
	}

	// Verify version mismatch error and resourceType fallback
	if _, _, err := reg.ResolveProfile(GuideCore, "9.9.9", "kenya-core-patient"); err == nil {
		t.Fatalf("expected version mismatch error")
	}
	if _, _, err := reg.ResolveProfile(GuideCore, "1.0.0", ""); err == nil {
		t.Fatalf("expected error on empty profile hint")
	}
	byCanonical, _, err := reg.ResolveProfile(GuideCore, "", "https://fhir.dha.go.ke/core/StructureDefinition/kenya-core-patient")
	if err != nil || byCanonical.ID != "kenya-core-patient" {
		t.Fatalf("canonical URL resolution failed: err=%v prof=%+v", err, byCanonical)
	}
	byResType, _, err := reg.ResolveProfile(GuideERx, "0.1.0", "MedicationRequest")
	if err != nil || byResType.ID != "ke-medication-request" {
		t.Fatalf("resourceType fallback failed: err=%v prof=%+v", err, byResType)
	}
	if allProfs := reg.ListProfiles(""); len(allProfs) < 70 {
		t.Fatalf("expected all embedded profiles across 6 guides, got %d", len(allProfs))
	}
}

func TestPackageManagerLoadAndAuditCanonicalMismatches(t *testing.T) {
	pkgJSON := `{
		"name": "ke.fhir.core.custom",
		"version": "1.0.0",
		"canonical": "https://fhir.dha.go.ke/core",
		"notForPublication": true,
		"url": "file:///ig/output",
		"fhirVersions": ["4.0.1"],
		"title": "Kenya Core Implementation Guide"
	}`
	indexJSON := `{
		"files": [
			{"filename": "ImplementationGuide-ke.fhir.core.json", "resourceType": "ImplementationGuide", "id": "ke.fhir.core", "url": "https://fhir.dha.go.ke/core/ImplementationGuide/ke.fhir.core"},
			{"filename": "StructureDefinition-kenya-core-patient.json", "resourceType": "StructureDefinition", "id": "kenya-core-patient", "url": "https://fhir.dha.go.ke/core/StructureDefinition/kenya-core-patient", "kind": "resource", "type": "Patient"},
			{"filename": "CodeSystem-approval-status-cs.json", "resourceType": "CodeSystem", "id": "approval-status-cs", "url": "https://fhir.dha.go.ke/terminology/CodeSystem/approval-status-cs"}
		]
	}`
	sdJSON := `{
		"resourceType": "StructureDefinition",
		"id": "kenya-core-patient",
		"url": "https://fhir.dha.go.ke/core/StructureDefinition/kenya-core-patient",
		"kind": "resource",
		"type": "Patient",
		"differential": {
			"element": [
				{"path": "Patient.identifier", "min": 1, "max": "*"},
				{"path": "Patient.identifier", "sliceName": "shaNumber", "min": 0, "max": "1"},
				{"path": "Patient.identifier.system", "min": 1, "patternUri": "https://fhir.dha.go.ke/fhir/identifier/shanumber"},
				{"path": "Patient.birthDate", "min": 1, "max": "1", "type": [{"code": "date"}]}
			]
		}
	}`
	tgz := buildTestPackageTGZ(t, pkgJSON, indexJSON, map[string]string{
		"package/ImplementationGuide-ke.fhir.core.json":       `{"resourceType":"ImplementationGuide","status":"active"}`,
		"package/StructureDefinition-kenya-core-patient.json": sdJSON,
		"package/CodeSystem-approval-status-cs.json":          `{"resourceType":"CodeSystem","id":"approval-status-cs"}`,
	})

	sum := sha256.Sum256(tgz)
	validSHA := hex.EncodeToString(sum[:])

	reg := NewRegistry()
	pm := NewPackageManager(reg, "")

	// Wrong checksum must fail
	if _, err := pm.LoadFromTarGz(GuideCore, bytes.NewReader(tgz), strings.Repeat("0", 64)); err == nil {
		t.Fatalf("expected checksum mismatch error")
	}

	// Valid checksum succeeds and records CI_BUILD_ARTIFACT, PACKAGE_NAME_ALIAS_DRIFT, and CANONICAL_URL_MISMATCH
	res, err := pm.LoadFromTarGz(GuideCore, bytes.NewReader(tgz), validSHA)
	if err != nil {
		t.Fatalf("LoadFromTarGz failed: %v", err)
	}
	if !res.ChecksumMatched || res.LoadedProfiles != 1 {
		t.Fatalf("unexpected load result: %+v", res)
	}

	var foundCI, foundDrift, foundMismatch bool
	for _, iss := range res.UpstreamIssues {
		switch iss.IssueType {
		case "CI_BUILD_ARTIFACT":
			foundCI = true
		case "PACKAGE_NAME_ALIAS_DRIFT":
			foundDrift = true
		case "CANONICAL_URL_MISMATCH":
			if iss.ResourceID == "approval-status-cs" {
				foundMismatch = true
			}
		}
	}
	if !foundCI || !foundDrift || !foundMismatch {
		t.Fatalf("expected CI, drift, and canonical mismatch issues, got %+v", res.UpstreamIssues)
	}

	prof, _, err := reg.ResolveProfile(GuideCore, "1.0.0", "kenya-core-patient")
	if err != nil {
		t.Fatal(err)
	}
	if prof.Slices["Patient.identifier"]["shaNumber"].FixedSystem != "https://fhir.dha.go.ke/fhir/identifier/shanumber" {
		t.Fatalf("expected shaNumber fixed system parsed from differential")
	}

	// Verify DiffProfiles detects ADDED_MANDATORY, CARDINALITY_TIGHTENED, BINDING_CHANGED, and REMOVED_ELEMENT
	oldProf := &ProfileDefinition{
		ID: "kenya-core-patient",
		Elements: map[string]ElementConstraint{
			"Patient.identifier": {Path: "Patient.identifier", Min: 0},
			"Patient.gender":     {Path: "Patient.gender", Min: 1, BindingValueSet: "http://old.example/vs"},
			"Patient.legacy":     {Path: "Patient.legacy", Min: 0},
		},
	}
	newer := &ProfileDefinition{
		ID: "kenya-core-patient",
		Elements: map[string]ElementConstraint{
			"Patient.identifier": {Path: "Patient.identifier", Min: 1},
			"Patient.gender":     {Path: "Patient.gender", Min: 1, BindingValueSet: "http://new.example/vs"},
			"Patient.telecom":    {Path: "Patient.telecom", Min: 1, Max: "*"},
		},
	}
	changes := DiffProfiles(oldProf, newer)
	b, _ := json.Marshal(changes)
	for _, expectedType := range []string{"ADDED_MANDATORY", "CARDINALITY_TIGHTENED", "BINDING_CHANGED", "REMOVED_ELEMENT"} {
		if !bytes.Contains(b, []byte(expectedType)) {
			t.Fatalf("expected %s in DiffProfiles output, got %s", expectedType, string(b))
		}
	}
}

func TestPackageManagerFetchAndCache(t *testing.T) {
	pkgJSON := `{
		"name": "ke.fhir.erx",
		"version": "0.1.0",
		"canonical": "https://fhir.dha.go.ke/erx",
		"notForPublication": false,
		"url": "https://fhir.dha.go.ke/erx",
		"fhirVersions": ["4.0.1"],
		"title": "Kenya ePrescription IG"
	}`
	indexJSON := `{"files":[{"filename":"StructureDefinition-ke-medication-request.json","resourceType":"StructureDefinition","id":"ke-medication-request","url":"https://fhir.dha.go.ke/erx/StructureDefinition/ke-medication-request"}]}`
	sdJSON := `{"resourceType":"StructureDefinition","id":"ke-medication-request","url":"https://fhir.dha.go.ke/erx/StructureDefinition/ke-medication-request","kind":"resource","type":"MedicationRequest","differential":{"element":[{"path":"MedicationRequest.status","min":1,"max":"1"}]}}`
	tgz := buildTestPackageTGZ(t, pkgJSON, indexJSON, map[string]string{
		"package/StructureDefinition-ke-medication-request.json": sdJSON,
	})
	sum := sha256.Sum256(tgz)
	shaHex := hex.EncodeToString(sum[:])

	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_, _ = w.Write(tgz)
	}))
	defer srv.Close()

	reg := NewRegistry()
	desc, _ := reg.ResolveGuide("erx")
	desc.DownloadURL = srv.URL + "/package.tgz"
	desc.SHA256 = shaHex
	reg.RegisterGuide(desc)

	cacheDir := t.TempDir()
	pm := NewPackageManager(reg, cacheDir)

	// First fetch hits HTTP and populates cache
	res1, err := pm.FetchOfficialPackage(context.Background(), GuideERx)
	if err != nil || res1.LoadedProfiles != 1 || hits != 1 {
		t.Fatalf("first fetch failed: err=%v hits=%d res=%+v", err, hits, res1)
	}
	cachedFile := filepath.Join(cacheDir, "erx-0.1.0.tgz")
	if _, err := os.Stat(cachedFile); err != nil {
		t.Fatalf("expected cached file at %s: %v", cachedFile, err)
	}

	// Second fetch reads from cache without hitting HTTP
	res2, err := pm.FetchOfficialPackage(context.Background(), GuideERx)
	if err != nil || !res2.ChecksumMatched || hits != 1 {
		t.Fatalf("second fetch should use cache: err=%v hits=%d", err, hits)
	}
}
