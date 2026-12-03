package validation_test

import (
	"fmt"

	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
	"github.com/villefridus-ii-gitau/kenya-fhir/terminology"
	"github.com/villefridus-ii-gitau/kenya-fhir/validation"
)

func ExampleValidator_ValidateResource() {
	v := validation.NewValidator(profiles.NewRegistry(), terminology.NewRegistry())
	patient := map[string]any{
		"resourceType": "Patient",
		"id":           "P10023",
		"meta":         map[string]any{"profile": []any{"https://fhir.dha.go.ke/core/StructureDefinition/kenya-core-patient"}},
		"identifier":   []any{map[string]any{"system": "https://fhir.dha.go.ke/fhir/identifier/shanumber", "value": "P10023"}},
		"name":         []any{map[string]any{"family": "Wanjiku", "given": []any{"Jane"}}},
		"gender":       "female",
		"birthDate":    "1995-06-10",
	}

	res := v.ValidateResource(profiles.GuideCore, "1.0.0", "kenya-core-patient", patient)
	fmt.Println(res.Valid, res.ErrorCount())
	// Output:
	// true 0
}

func ExampleToOperationOutcome() {
	v := validation.NewValidator(profiles.NewRegistry(), terminology.NewRegistry())
	invalid := map[string]any{"resourceType": "Patient"}
	res := v.ValidateResource(profiles.GuideCore, "1.0.0", "kenya-core-patient", invalid)
	oo := validation.ToOperationOutcome(res)
	fmt.Println(oo["resourceType"], res.Valid)
	// Output:
	// OperationOutcome false
}
