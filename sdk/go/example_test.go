package kenyafhir_test

import (
	"fmt"

	kenyafhir "github.com/villefridus-ii-gitau/kenya-fhir/sdk/go"
)

func ExampleNewAdapter() {
	adapter, err := kenyafhir.NewAdapter(kenyafhir.Config{
		Guide:            kenyafhir.GuideCore,
		Version:          "1.0.0",
		StrictValidation: true,
	})
	if err != nil {
		panic(err)
	}

	_, err = adapter.RegisterMapping([]byte(`
name: patient_mapping
guide: core
resource: Patient
profile: kenya-core-patient
id_field: patient_id
fields:
  patient_id:
    target: id
  sha_number:
    target: identifier[shaNumber].value
  full_name:
    targets:
      - target: name[0].text
      - target: name[0].given
        transform: split_name_given
      - target: name[0].family
        transform: split_name_family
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

	res, err := adapter.ToFHIR("patient_mapping", map[string]any{
		"patient_id": "P10023",
		"sha_number": "SHA-900123",
		"full_name":  "Jane Wanjiku",
		"birth_date": "1995-06-10",
		"gender":     "F",
	})
	if err != nil {
		panic(err)
	}
	fmt.Println(res.Resource["resourceType"], res.Resource["gender"], res.Validation.Valid)
	// Output:
	// Patient female true
}

func ExampleAdapter_ComposeBundle() {
	adapter, err := kenyafhir.NewAdapter(kenyafhir.Config{
		Guide:   kenyafhir.GuideCore,
		Version: "1.0.0",
	})
	if err != nil {
		panic(err)
	}

	_, _ = adapter.RegisterMapping([]byte(`
name: patient_mapping
guide: core
resource: Patient
profile: kenya-core-patient
id_field: patient_id
fields:
  patient_id:
    target: id
  sha_number:
    target: identifier[shaNumber].value
  full_name:
    targets:
      - target: name[0].text
      - target: name[0].given
        transform: split_name_given
      - target: name[0].family
        transform: split_name_family
  birth_date:
    target: birthDate
    transform: date
  gender:
    target: gender
`))

	_, _ = adapter.RegisterMapping([]byte(`
name: encounter_mapping
guide: core
resource: Encounter
profile: kenya-core-encounter
id_field: encounter_id
defaults:
  status: finished
  class:
    system: http://terminology.hl7.org/CodeSystem/v3-ActCode
    code: AMB
fields:
  encounter_id:
    target: id
  patient_id:
    target: subject
    transform: reference
    reference_resource: Patient
`))

	bundle, valRes, err := adapter.ComposeBundle(kenyafhir.BundleOptions{
		Type:        "transaction",
		UseUUIDs:    true,
		ResolveRefs: true,
	}, []kenyafhir.BundleItem{
		{MappingName: "patient_mapping", Record: map[string]any{"patient_id": "P10023", "sha_number": "SHA-900123", "full_name": "Jane Wanjiku", "birth_date": "1995-06-10", "gender": "female"}},
		{MappingName: "encounter_mapping", Record: map[string]any{"encounter_id": "ENC-1", "patient_id": "P10023"}},
	})
	if err != nil {
		panic(err)
	}
	fmt.Println(bundle["resourceType"], bundle["type"], valRes.Valid)
	// Output:
	// Bundle transaction true
}
