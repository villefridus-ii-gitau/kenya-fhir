// Command schema_validation demonstrates validating FHIR resources and Bundles
// across Kenya DHA guides, inspecting OperationOutcome reports, auditing a FHIR
// NPM package.tgz, and detecting breaking changes on guide upgrades.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"log"
	"os"

	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
	kenyafhir "github.com/villefridus-ii-gitau/kenya-fhir/sdk/go"
	"github.com/villefridus-ii-gitau/kenya-fhir/validation"
)

func main() {
	adapter, err := kenyafhir.NewAdapter(kenyafhir.Config{
		Guide:   kenyafhir.GuideCore,
		Version: "1.0.0",
	})
	if err != nil {
		log.Fatal(err)
	}

	// 1. Validate a valid Kenya Core Patient fixture.
	validBytes, err := os.ReadFile("./examples/data/valid_patient_fhir.json")
	if err != nil {
		log.Fatal(err)
	}
	var validPatient map[string]any
	_ = json.Unmarshal(validBytes, &validPatient)
	vr := adapter.Validate(validPatient, "kenya-core-patient")
	fmt.Printf("1. Valid Patient check: valid=%v errors=%d\n", vr.Valid, vr.ErrorCount())

	// 2. Validate an invalid Patient fixture and render FHIR OperationOutcome.
	invalidBytes, err := os.ReadFile("./examples/data/invalid_patient_fhir.json")
	if err != nil {
		log.Fatal(err)
	}
	var invalidPatient map[string]any
	_ = json.Unmarshal(invalidBytes, &invalidPatient)
	badVR := adapter.Validate(invalidPatient, "kenya-core-patient")
	oo := validation.ToOperationOutcome(badVR)
	ooJSON, _ := json.MarshalIndent(oo, "", "  ")
	fmt.Printf("2. Invalid Patient OperationOutcome (valid=%v errors=%d):\n%s\n\n", badVR.Valid, badVR.ErrorCount(), string(ooJSON))

	// 3. Validate a transaction Bundle fixture.
	bundleBytes, err := os.ReadFile("./examples/data/valid_transaction_bundle.json")
	if err != nil {
		log.Fatal(err)
	}
	var bundle map[string]any
	_ = json.Unmarshal(bundleBytes, &bundle)
	bvr := adapter.Validate(bundle, "")
	fmt.Printf("3. Transaction Bundle validation: valid=%v issues=%d\n", bvr.Valid, len(bvr.Issues))

	// 4. Audit a DHA FHIR NPM package (.tgz) for CI flags and canonical URL mismatches.
	tgzBuf := buildSamplePackageArchive()
	pm := profiles.NewPackageManager(adapter.Profiles(), "")
	auditRes, err := pm.LoadFromTarGz(profiles.GuideCore, tgzBuf, "")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("4. Audited package %s v%s: loadedProfiles=%d upstreamIssues=%d\n",
		auditRes.Descriptor.PackageName, auditRes.Descriptor.Version, auditRes.LoadedProfiles, len(auditRes.UpstreamIssues))

	// 5. Detect breaking profile changes when upgrading a DHA guide.
	_, _ = adapter.RegisterMapping([]byte(`
name: patient_upgrade_watch
guide: core
resource: Patient
profile: kenya-core-patient
fields:
  sha_number:
    target: identifier[shaNumber].value
`))
	upgraded := &profiles.ProfileDefinition{
		ID:           "kenya-core-patient",
		Guide:        profiles.GuideCore,
		ResourceType: "Patient",
		Elements: map[string]profiles.ElementConstraint{
			"Patient.identifier": {Path: "Patient.identifier", Min: 1},
			"Patient.telecom":    {Path: "Patient.telecom", Min: 1, Max: "*"},
		},
	}
	impacts := adapter.CheckGuideUpgrade(upgraded)
	fmt.Printf("5. Guide upgrade impact check: %d affected mapping(s)\n", len(impacts))
}

func buildSamplePackageArchive() *bytes.Buffer {
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	add := func(name, content string) {
		_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(content))})
		_, _ = tw.Write([]byte(content))
	}
	add("package/package.json", `{
		"name": "ke.fhir.core",
		"version": "1.0.0",
		"canonical": "https://fhir.dha.go.ke/core",
		"notForPublication": true,
		"url": "file:///ig/output",
		"fhirVersions": ["4.0.1"],
		"title": "Kenya Core Implementation Guide"
	}`)
	add("package/.index.json", `{
		"files": [
			{"filename": "CodeSystem-example.json", "resourceType": "CodeSystem", "id": "example", "url": "https://fhir.dha.go.ke/terminology/CodeSystem/example"}
		]
	}`)
	add("package/CodeSystem-example.json", `{"resourceType":"CodeSystem","id":"example"}`)
	_ = tw.Close()
	_ = gw.Close()
	return &buf
}
