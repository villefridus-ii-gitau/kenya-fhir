package kenyafhir_test

import (
	"fmt"

	kenyafhir "github.com/villefridus-ii-gitau/kenya-fhir"
)

func ExampleTransform() {
	// No adapter or mapping file is needed: import the package and call a function.
	res, err := kenyafhir.Transform([]byte(patientMapping), patientRecord())
	if err != nil {
		panic(err)
	}
	fmt.Println(res.Resource["resourceType"], res.Resource["gender"], res.Validation.Valid)
	// Output: Patient female true
}

func ExampleValidate() {
	result, err := kenyafhir.Validate(map[string]any{
		"resourceType": "Patient",
		"id":           "P10023",
		"meta": map[string]any{
			"profile": []any{"https://fhir.dha.go.ke/core/StructureDefinition/kenya-core-patient"},
		},
		"identifier": []any{map[string]any{
			"system": "https://fhir.dha.go.ke/fhir/identifier/shanumber",
			"value":  "SHA-900123",
		}},
		"name":      []any{map[string]any{"text": "Jane Wanjiku", "family": "Wanjiku", "given": []any{"Jane"}}},
		"gender":    "female",
		"birthDate": "1995-06-10",
	}, kenyafhir.WithGuide(kenyafhir.GuideCore))
	if err != nil {
		panic(err)
	}
	fmt.Println(result.Guide, result.Valid)
	// Output: core true
}

func ExampleTransformFile() {
	res, err := kenyafhir.TransformFile("examples/mappings/patient_mapping.yaml", patientRecord())
	if err != nil {
		panic(err)
	}
	fmt.Println(res.Resource["resourceType"], res.Resource["id"])
	// Output: Patient P10023
}
