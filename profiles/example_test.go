package profiles_test

import (
	"fmt"

	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
)

func ExampleRegistry_ResolveGuide() {
	reg := profiles.NewRegistry()
	desc, err := reg.ResolveGuide("fhir.kenyaClaimsIG")
	if err != nil {
		panic(err)
	}
	fmt.Println(desc.ID, desc.PackageName, desc.Version, desc.Status)
	// Output:
	// eclaims ke.fhir.eclaims 0.1.0 draft
}

func ExampleDiffProfiles() {
	oldProf := &profiles.ProfileDefinition{
		ID: "kenya-core-patient",
		Elements: map[string]profiles.ElementConstraint{
			"Patient.gender": {Path: "Patient.gender", Min: 1},
		},
	}
	newProf := &profiles.ProfileDefinition{
		ID: "kenya-core-patient",
		Elements: map[string]profiles.ElementConstraint{
			"Patient.gender":  {Path: "Patient.gender", Min: 1},
			"Patient.telecom": {Path: "Patient.telecom", Min: 1, Max: "*"},
		},
	}
	changes := profiles.DiffProfiles(oldProf, newProf)
	fmt.Println(len(changes), changes[0].ChangeType, changes[0].Breaking)
	// Output:
	// 1 ADDED_MANDATORY true
}
