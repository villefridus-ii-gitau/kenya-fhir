// Command mode_a_transform demonstrates Mode A (database-free) bidirectional
// FHIR R4 transformation, custom ConceptMap registration, explicit error handling
// for unmapped local clinical codes, and StructureMap export/import.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"

	"github.com/villefridus-ii-gitau/kenya-fhir/mapping"
	kenyafhir "github.com/villefridus-ii-gitau/kenya-fhir/sdk/go"
	"github.com/villefridus-ii-gitau/kenya-fhir/terminology"
)

func main() {
	adapter, err := kenyafhir.NewAdapter(kenyafhir.Config{
		Guide:            kenyafhir.GuideCore,
		Version:          "1.0.0",
		MappingsDir:      "./examples/mappings",
		StrictValidation: true,
	})
	if err != nil {
		log.Fatalf("initializing adapter: %v", err)
	}

	// 1. Forward transformation: plain application record -> Kenya Core Patient JSON.
	appPatient := map[string]any{
		"patient_id":  "P10023",
		"sha_number":  "SHA-900123",
		"national_id": "32109876",
		"phone":       "0712345678",
		"full_name":   "Jane Wanjiku",
		"birth_date":  "10/06/1995",
		"gender":      "F",
	}

	res, err := adapter.ToFHIR("patient_mapping", appPatient)
	if err != nil {
		log.Fatalf("ToFHIR failed: %v", err)
	}
	fmt.Printf("1. Generated Kenya Core Patient (valid=%v):\n%s\n\n", res.Validation.Valid, string(res.JSON))

	// 2. Reverse transformation: incoming FHIR resource -> application object, preserving extra fields.
	res.Resource["maritalStatus"] = map[string]any{
		"coding": []any{map[string]any{"system": "http://terminology.hl7.org/CodeSystem/v3-MaritalStatus", "code": "M"}},
		"text":   "Married",
	}
	roundTrip, err := adapter.FromFHIR("patient_mapping", res.Resource)
	if err != nil {
		log.Fatalf("FromFHIR failed: %v", err)
	}
	rtJSON, _ := json.MarshalIndent(roundTrip, "", "  ")
	fmt.Printf("2. Reverse-mapped application record:\n%s\n\n", string(rtJSON))

	// 3. Approved ConceptMap translation vs explicit ErrUnmappedClinicalCode.
	adapter.Terminology().RegisterConceptMap("clinic-dx", "local-clinic", "http://hl7.org/fhir/sid/icd-10", map[string]terminology.Coding{
		"MAL01": {System: "http://hl7.org/fhir/sid/icd-10", Code: "B50.9", Display: "Plasmodium falciparum malaria, unspecified"},
	})
	_, err = adapter.RegisterMapping([]byte(`
name: local_condition
guide: kps
version: "0.1.0"
resource: Condition
profile: ke-kps-condition
id_field: id
fields:
  id:
    target: id
  patient_id:
    target: subject
    transform: reference
    reference_resource: Patient
  local_dx:
    target: code
    transform: codeable_concept
    concept_map: clinic-dx
`))
	if err != nil {
		log.Fatal(err)
	}

	if _, err := adapter.ToFHIR("local_condition", map[string]any{
		"id":         "C-1",
		"patient_id": "P10023",
		"local_dx":   "UNKNOWN_DX",
	}); errors.Is(err, terminology.ErrUnmappedClinicalCode) {
		fmt.Printf("3. Unmapped clinical code explicitly blocked: %v\n\n", err)
	}

	// 4. Export to HL7 FHIR R4 StructureMap and import back.
	sm, err := adapter.ExportStructureMap("patient_mapping")
	if err != nil {
		log.Fatal(err)
	}
	imported, err := mapping.ImportStructureMap(sm)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("4. Exported & re-imported StructureMap %q (%d fields)\n", imported.Name, len(imported.Fields))
}
