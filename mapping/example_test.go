package mapping_test

import (
	"fmt"

	"github.com/villefridus-ii-gitau/kenya-fhir/mapping"
	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
	"github.com/villefridus-ii-gitau/kenya-fhir/terminology"
)

func ExampleEngine_ToFHIR() {
	eng := mapping.NewEngine(profiles.NewRegistry(), terminology.NewRegistry())
	spec, err := mapping.ParseMapping([]byte(`
name: patient_basic
guide: core
resource: Patient
profile: kenya-core-patient
id_field: patient_id
fields:
  patient_id:
    target: identifier[shaNumber].value
  birth_date:
    target: birthDate
    transform: date
  gender:
    target: gender
    concept_map: kenya-gender
`))
	if err != nil {
		panic(err)
	}
	eng.RegisterSpec(spec)

	res, err := eng.ToFHIR("patient_basic", map[string]any{
		"patient_id": "P10023",
		"birth_date": "10/06/1995",
		"gender":     "F",
	})
	if err != nil {
		panic(err)
	}
	fmt.Println(res["id"], res["birthDate"], res["gender"])
	// Output:
	// P10023 1995-06-10 female
}

func ExampleExportStructureMap() {
	profReg := profiles.NewRegistry()
	prof, _, _ := profReg.ResolveProfile(profiles.GuideCore, "1.0.0", "kenya-core-patient")
	spec, _ := mapping.ParseMapping([]byte(`
name: patient_sm
guide: core
resource: Patient
profile: kenya-core-patient
fields:
  birth_date:
    target: birthDate
    transform: date
`))
	sm := mapping.ExportStructureMap(spec, prof)
	fmt.Println(sm["resourceType"], sm["id"])
	// Output:
	// StructureMap patient_sm
}
