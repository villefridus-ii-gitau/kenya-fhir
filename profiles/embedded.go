package profiles

// loadEmbedded populates the Registry with verified metadata and core profile definitions
// inspected from the six official Digital Health Agency (DHA) Kenya FHIR R4 packages.
func loadEmbedded(r *Registry) {
	guides := []*GuideDescriptor{
		{
			ID:                GuideCore,
			PackageName:       "ke.fhir.core",
			Aliases:           []string{"kenya-core", "fhir.kenyaCore"},
			Title:             "Kenya Core Implementation Guide",
			Version:           "1.0.0",
			FHIRVersion:       "4.0.1",
			Status:            StatusActive,
			BuildMaturity:     MaturityCIBuild,
			NotForPublication: true,
			ManifestURLField:  "file:///ig/output",
			CanonicalURL:      "https://fhir.dha.go.ke/core",
			DownloadURL:       "https://fhir.dha.go.ke/ig/core/package.tgz",
			SHA256:            "59a7d93f5b7691e31d27d8af62ba029fff40083e4b5c1e518ae7c76d630dedd9",
			Dependencies: map[string]string{
				"hl7.fhir.r4.core":          "4.0.1",
				"hl7.terminology.r4":        "7.4.0",
				"hl7.fhir.uv.extensions.r4": "5.3.0",
				"hl7.fhir.uv.ips":           "1.1.0",
			},
			Jurisdiction:       "urn:iso:std:iso:3166#KE",
			ExpectedMismatches: 93,
		},
		{
			ID:                GuideEClaims,
			PackageName:       "ke.fhir.eclaims",
			Aliases:           []string{"fhir.kenyaClaimsIG", "claims"},
			Title:             "Kenya eClaims Implementation Guide",
			Version:           "0.1.0",
			FHIRVersion:       "4.0.1",
			Status:            StatusDraft,
			BuildMaturity:     MaturityCIBuild,
			NotForPublication: true,
			ManifestURLField:  "file:///ig/output",
			CanonicalURL:      "https://fhir.dha.go.ke/claims",
			DownloadURL:       "https://fhir.dha.go.ke/ig/eclaims/package.tgz",
			SHA256:            "a8b8fd77c3495497483fb929d0751a868dcfd5c53e971b17ae31de543de3f63d",
			Dependencies: map[string]string{
				"hl7.fhir.r4.core":          "4.0.1",
				"hl7.fhir.uv.extensions.r4": "5.3.0",
				"hl7.terminology.r4":        "7.1.0",
			},
			Jurisdiction:       "urn:iso:std:iso:3166#KE",
			ExpectedMismatches: 93,
		},
		{
			ID:                GuideKPS,
			PackageName:       "ke.fhir.patient-summary",
			Aliases:           []string{"ke.fhir.kps", "patient-summary"},
			Title:             "Kenya Patient Summary Implementation Guide",
			Version:           "0.1.0",
			FHIRVersion:       "4.0.1",
			Status:            StatusDraft,
			BuildMaturity:     MaturityCIBuild,
			NotForPublication: true,
			ManifestURLField:  "file:///ig/output",
			CanonicalURL:      "https://fhir.dha.go.ke/kps",
			DownloadURL:       "https://fhir.dha.go.ke/ig/kps/package.tgz",
			SHA256:            "efd4df109811c087a41f520ac2af7e330f2d926389e21e9675a6f2f47f344439",
			Dependencies: map[string]string{
				"hl7.fhir.r4.core":          "4.0.1",
				"hl7.terminology.r4":        "7.3.0",
				"hl7.fhir.uv.extensions.r4": "5.3.0",
				"hl7.fhir.uv.ips":           "2.0.0",
			},
			Jurisdiction:       "urn:iso:std:iso:3166#KE",
			ExpectedMismatches: 379,
		},
		{
			ID:                GuideERx,
			PackageName:       "ke.fhir.eprescription",
			Aliases:           []string{"ke.fhir.erx", "eprescription"},
			Title:             "Kenya ePrescription Implementation Guide",
			Version:           "0.1.0",
			FHIRVersion:       "4.0.1",
			Status:            StatusDraft,
			BuildMaturity:     MaturityCIBuild,
			NotForPublication: true,
			ManifestURLField:  "file:///ig/output",
			CanonicalURL:      "https://fhir.dha.go.ke/erx",
			DownloadURL:       "https://fhir.dha.go.ke/ig/erx/package.tgz",
			SHA256:            "3380655c230ef6ea183d3717e0cafd49eccdbcf26c3494d7ebb72671d5894f4b",
			Dependencies: map[string]string{
				"hl7.fhir.r4.core":          "4.0.1",
				"hl7.terminology.r4":        "7.3.0",
				"hl7.fhir.uv.extensions.r4": "5.3.0",
			},
			Jurisdiction:       "urn:iso:std:iso:3166#KE",
			ExpectedMismatches: 54,
		},
		{
			ID:                GuideEMS,
			PackageName:       "fhir.kenyaEmergencyIG",
			Aliases:           []string{"ke.fhir.ems", "kenya-emergency"},
			Title:             "Kenya Emergency FHIR Implementation Guide",
			Version:           "1.0.0",
			FHIRVersion:       "4.0.1",
			Status:            StatusActive,
			BuildMaturity:     MaturityCIBuild,
			NotForPublication: true,
			ManifestURLField:  "file:///ig/output",
			CanonicalURL:      "https://fhir.dha.go.ke/ems",
			DownloadURL:       "https://fhir.dha.go.ke/ig/ems/package.tgz",
			SHA256:            "d42d03755ae70d6ff75859a55d0a6a2e394d5f09bdb22d82b59595db2700d96d",
			Dependencies: map[string]string{
				"hl7.fhir.r4.core":          "4.0.1",
				"hl7.terminology.r4":        "7.5.0",
				"hl7.fhir.uv.extensions.r4": "5.4.0",
			},
			Jurisdiction:       "urn:iso:std:iso:3166#KE",
			ExpectedMismatches: 2,
		},
		{
			ID:                GuideNCCP,
			PackageName:       "ke.fhir.nccp",
			Aliases:           []string{"kenya-nccp", "nccp-oncology"},
			Title:             "Kenya National Cancer Control Programme (NCCP) Implementation Guide",
			Version:           "1.0.0",
			FHIRVersion:       "4.0.1",
			Status:            StatusActive,
			BuildMaturity:     MaturityCIBuild,
			NotForPublication: true,
			ManifestURLField:  "file:///ig/output",
			CanonicalURL:      "https://fhir.dha.go.ke/nccp",
			DownloadURL:       "https://fhir.dha.go.ke/ig/nccp/package.tgz",
			SHA256:            "0939d9691a94efdd75a2b486407b66c262f862067b3df4e054a4d1ccc63c137c",
			Dependencies: map[string]string{
				"hl7.fhir.r4.core":          "4.0.1",
				"hl7.terminology.r4":        "7.3.0",
				"hl7.fhir.uv.extensions.r4": "5.3.0",
			},
			Jurisdiction:       "urn:iso:std:iso:3166#KE",
			ExpectedMismatches: 126,
		},
	}

	for _, g := range guides {
		r.RegisterGuide(g)
		if g.NotForPublication || g.ManifestURLField == "file:///ig/output" {
			r.RecordIssues(g.ID, []UpstreamIssue{
				{
					Guide:       g.ID,
					PackageName: g.PackageName,
					IssueType:   "CI_BUILD_ARTIFACT",
					Message:     "Official package.json sets notForPublication=true and url=file:///ig/output; treat as CI/dev build artifact",
				},
			})
		}
	}

	registerCoreProfiles(r)
	registerEClaimsProfiles(r)
	registerKPSProfiles(r)
	registerERxProfiles(r)
	registerEMSProfiles(r)
	registerNCCPProfiles(r)
}

func patientIdentifierSlices() map[string]SliceDefinition {
	return map[string]SliceDefinition{
		"shaNumber": {
			Name:              "shaNumber",
			DiscriminatorPath: "system",
			FixedSystem:       "https://fhir.dha.go.ke/fhir/identifier/shanumber",
			Min:               0,
			Max:               "1",
		},
		"nationalId": {
			Name:              "nationalId",
			DiscriminatorPath: "system",
			FixedSystem:       "https://fhir.dha.go.ke/fhir/identifier/nationalid",
			Min:               0,
			Max:               "1",
		},
		"phoneNumber": {
			Name:              "phoneNumber",
			DiscriminatorPath: "system",
			FixedSystem:       "https://fhir.dha.go.ke/fhir/identifier/phonenumber",
			Min:               0,
			Max:               "1",
		},
		"householdNumber": {
			Name:              "householdNumber",
			DiscriminatorPath: "system",
			FixedSystem:       "https://fhir.dha.go.ke/fhir/identifier/householdnumber",
			Min:               0,
			Max:               "1",
		},
	}
}

func registerCoreProfiles(r *Registry) {
	idSlices := patientIdentifierSlices()
	extSlices := map[string]SliceDefinition{
		"citizenship": {
			Name:              "citizenship",
			DiscriminatorPath: "url",
			ExtensionURL:      "https://fhir.dha.go.ke/core/StructureDefinition/patient-ethnicity-extension",
			Min:               0,
			Max:               "1",
		},
		"personWithDisability": {
			Name:              "personWithDisability",
			DiscriminatorPath: "url",
			ExtensionURL:      "https://fhir.dha.go.ke/core/StructureDefinition/person-with-disability-extension",
			Min:               0,
			Max:               "1",
		},
	}

	r.RegisterProfile(&ProfileDefinition{
		ID:             "kenya-core-patient",
		Guide:          GuideCore,
		Version:        "1.0.0",
		ResourceType:   "Patient",
		CanonicalURL:   "https://fhir.dha.go.ke/core/StructureDefinition/kenya-core-patient",
		Title:          "Kenya Core Patient",
		Kind:           "resource",
		BaseDefinition: "http://hl7.org/fhir/StructureDefinition/Patient",
		Elements: map[string]ElementConstraint{
			"Patient.id":            {Path: "Patient.id", Min: 1, Max: "1", Types: []string{"id"}, MustSupport: true},
			"Patient.meta":          {Path: "Patient.meta", Min: 1, Max: "1", Types: []string{"Meta"}, MustSupport: true},
			"Patient.meta.profile":  {Path: "Patient.meta.profile", Min: 1, Max: "1", Types: []string{"canonical"}},
			"Patient.identifier":    {Path: "Patient.identifier", Min: 1, Max: "*", Types: []string{"Identifier"}, MustSupport: true, Slices: idSlices},
			"Patient.name":          {Path: "Patient.name", Min: 1, Max: "*", Types: []string{"HumanName"}, MustSupport: true},
			"Patient.name.family":   {Path: "Patient.name.family", Min: 1, Max: "1", Types: []string{"string"}},
			"Patient.name.given":    {Path: "Patient.name.given", Min: 1, Max: "*", Types: []string{"string"}, MustSupport: true},
			"Patient.gender":        {Path: "Patient.gender", Min: 1, Max: "1", Types: []string{"code"}, MustSupport: true, BindingValueSet: "https://fhir.dha.go.ke/terminology/ValueSet/administrative-gender-vs", BindingStrength: "required"},
			"Patient.birthDate":     {Path: "Patient.birthDate", Min: 1, Max: "1", Types: []string{"date"}, MustSupport: true},
			"Patient.maritalStatus": {Path: "Patient.maritalStatus", Min: 0, Max: "1", Types: []string{"CodeableConcept"}, MustSupport: true, BindingValueSet: "http://hl7.org/fhir/ValueSet/marital-status", BindingStrength: "extensible"},
		},
		Slices: map[string]map[string]SliceDefinition{
			"Patient.identifier": idSlices,
			"Patient.extension":  extSlices,
		},
		Extensions: map[string]string{
			"citizenship":          "https://fhir.dha.go.ke/core/StructureDefinition/patient-ethnicity-extension",
			"personWithDisability": "https://fhir.dha.go.ke/core/StructureDefinition/person-with-disability-extension",
		},
	})

	coreList := []struct {
		id, res, title string
		elements       map[string]ElementConstraint
	}{
		{
			id: "kenya-core-encounter", res: "Encounter", title: "Kenya Core Encounter",
			elements: map[string]ElementConstraint{
				"Encounter.id":      {Path: "Encounter.id", Min: 1, Max: "1", Types: []string{"id"}},
				"Encounter.status":  {Path: "Encounter.status", Min: 1, Max: "1", Types: []string{"code"}, BindingValueSet: "http://hl7.org/fhir/ValueSet/encounter-status", BindingStrength: "required"},
				"Encounter.class":   {Path: "Encounter.class", Min: 1, Max: "1", Types: []string{"Coding"}},
				"Encounter.subject": {Path: "Encounter.subject", Min: 1, Max: "1", Types: []string{"Reference"}},
			},
		},
		{
			id: "kenya-core-observation", res: "Observation", title: "Kenya Core Observation",
			elements: map[string]ElementConstraint{
				"Observation.status":  {Path: "Observation.status", Min: 1, Max: "1", Types: []string{"code"}, BindingValueSet: "http://hl7.org/fhir/ValueSet/observation-status", BindingStrength: "required"},
				"Observation.code":    {Path: "Observation.code", Min: 1, Max: "1", Types: []string{"CodeableConcept"}},
				"Observation.subject": {Path: "Observation.subject", Min: 1, Max: "1", Types: []string{"Reference"}},
			},
		},
		{
			id: "kenya-core-condition", res: "Condition", title: "Kenya Core Condition",
			elements: map[string]ElementConstraint{
				"Condition.code":    {Path: "Condition.code", Min: 1, Max: "1", Types: []string{"CodeableConcept"}},
				"Condition.subject": {Path: "Condition.subject", Min: 1, Max: "1", Types: []string{"Reference"}},
			},
		},
		{
			id: "kenya-core-organization", res: "Organization", title: "Kenya Core Organization",
			elements: map[string]ElementConstraint{
				"Organization.identifier": {Path: "Organization.identifier", Min: 1, Max: "*", Types: []string{"Identifier"}},
				"Organization.name":       {Path: "Organization.name", Min: 1, Max: "1", Types: []string{"string"}},
			},
		},
		{
			id: "practitioner-sha-ke", res: "Practitioner", title: "Kenya Core SHA Practitioner",
			elements: map[string]ElementConstraint{
				"Practitioner.identifier": {Path: "Practitioner.identifier", Min: 1, Max: "*", Types: []string{"Identifier"}},
				"Practitioner.name":       {Path: "Practitioner.name", Min: 1, Max: "*", Types: []string{"HumanName"}},
			},
		},
		{id: "kenya-core-practitionerrole", res: "PractitionerRole", title: "Kenya Core PractitionerRole"},
		{id: "kenya-core-location", res: "Location", title: "Kenya Core Location"},
		{id: "kenya-core-allergyintolerance", res: "AllergyIntolerance", title: "Kenya Core AllergyIntolerance"},
		{id: "kenya-core-procedure", res: "Procedure", title: "Kenya Core Procedure"},
		{id: "kenya-core-diagnosticreport", res: "DiagnosticReport", title: "Kenya Core DiagnosticReport"},
		{id: "kenya-core-servicerequest", res: "ServiceRequest", title: "Kenya Core ServiceRequest"},
		{id: "kenya-core-consent", res: "Consent", title: "Kenya Core Consent"},
		{id: "kenya-core-provenance", res: "Provenance", title: "Kenya Core Provenance"},
	}
	for _, item := range coreList {
		els := item.elements
		if els == nil {
			els = map[string]ElementConstraint{}
		}
		r.RegisterProfile(&ProfileDefinition{
			ID:             item.id,
			Guide:          GuideCore,
			Version:        "1.0.0",
			ResourceType:   item.res,
			CanonicalURL:   "https://fhir.dha.go.ke/core/StructureDefinition/" + item.id,
			Title:          item.title,
			Kind:           "resource",
			BaseDefinition: "http://hl7.org/fhir/StructureDefinition/" + item.res,
			Elements:       els,
		})
	}
}

func registerEClaimsProfiles(r *Registry) {
	claimElements := map[string]ElementConstraint{
		"Claim.status":    {Path: "Claim.status", Min: 1, Max: "1", Types: []string{"code"}, BindingValueSet: "http://hl7.org/fhir/ValueSet/fm-status", BindingStrength: "required"},
		"Claim.type":      {Path: "Claim.type", Min: 1, Max: "1", Types: []string{"CodeableConcept"}},
		"Claim.use":       {Path: "Claim.use", Min: 1, Max: "1", Types: []string{"code"}, BindingValueSet: "http://hl7.org/fhir/ValueSet/claim-use", BindingStrength: "required"},
		"Claim.patient":   {Path: "Claim.patient", Min: 1, Max: "1", Types: []string{"Reference"}},
		"Claim.created":   {Path: "Claim.created", Min: 1, Max: "1", Types: []string{"dateTime"}},
		"Claim.provider":  {Path: "Claim.provider", Min: 1, Max: "1", Types: []string{"Reference"}},
		"Claim.priority":  {Path: "Claim.priority", Min: 1, Max: "1", Types: []string{"CodeableConcept"}},
		"Claim.insurance": {Path: "Claim.insurance", Min: 1, Max: "*", Types: []string{"BackboneElement"}},
	}

	items := []struct {
		id, res, title string
		elements       map[string]ElementConstraint
	}{
		{"ke-eclaims-claim", "Claim", "Kenya eClaims Claim", claimElements},
		{"ke-eclaims-claimsubmission", "Claim", "Kenya eClaims Claim Submission", claimElements},
		{"ke-eclaims-claimbase", "Claim", "Kenya eClaims Claim Base", claimElements},
		{"ke-eclaims-oncologypreauth", "Claim", "Kenya eClaims Oncology Pre-Auth", claimElements},
		{"ke-eclaims-surgicalpreauth", "Claim", "Kenya eClaims Surgical Pre-Auth", claimElements},
		{"ke-eclaims-renalpreauth", "Claim", "Kenya eClaims Renal Pre-Auth", claimElements},
		{"ke-eclaims-imagingpreauth", "Claim", "Kenya eClaims Imaging Pre-Auth", claimElements},
		{"ke-eclaims-opticalpreauth", "Claim", "Kenya eClaims Optical Pre-Auth", claimElements},
		{"ke-eclaims-claimresponse", "ClaimResponse", "Kenya eClaims ClaimResponse", map[string]ElementConstraint{
			"ClaimResponse.status":  {Path: "ClaimResponse.status", Min: 1, Max: "1", Types: []string{"code"}, BindingValueSet: "http://hl7.org/fhir/ValueSet/fm-status", BindingStrength: "required"},
			"ClaimResponse.outcome": {Path: "ClaimResponse.outcome", Min: 1, Max: "1", Types: []string{"code"}},
			"ClaimResponse.patient": {Path: "ClaimResponse.patient", Min: 1, Max: "1", Types: []string{"Reference"}},
		}},
		{"ke-eclaims-patient", "Patient", "Kenya eClaims Patient", map[string]ElementConstraint{
			"Patient.identifier": {Path: "Patient.identifier", Min: 1, Max: "*", Types: []string{"Identifier"}, Slices: patientIdentifierSlices()},
			"Patient.name":       {Path: "Patient.name", Min: 1, Max: "*", Types: []string{"HumanName"}},
			"Patient.gender":     {Path: "Patient.gender", Min: 1, Max: "1", Types: []string{"code"}, BindingValueSet: "https://fhir.dha.go.ke/terminology/ValueSet/administrative-gender-vs", BindingStrength: "required"},
		}},
		{"ke-eclaims-coverage", "Coverage", "Kenya eClaims Coverage", map[string]ElementConstraint{
			"Coverage.status":      {Path: "Coverage.status", Min: 1, Max: "1", Types: []string{"code"}, BindingValueSet: "http://hl7.org/fhir/ValueSet/fm-status", BindingStrength: "required"},
			"Coverage.beneficiary": {Path: "Coverage.beneficiary", Min: 1, Max: "1", Types: []string{"Reference"}},
			"Coverage.payor":       {Path: "Coverage.payor", Min: 1, Max: "*", Types: []string{"Reference"}},
		}},
		{"ke-eclaims-encounter", "Encounter", "Kenya eClaims Encounter", nil},
		{"ke-eclaims-organization", "Organization", "Kenya eClaims Organization", nil},
		{"ke-eclaims-practitioner", "Practitioner", "Kenya eClaims Practitioner", nil},
		{"ke-eclaims-condition", "Condition", "Kenya eClaims Condition", nil},
		{"ke-eclaims-medicationrequest", "MedicationRequest", "Kenya eClaims MedicationRequest", nil},
		{"ke-eclaims-medicationdispense", "MedicationDispense", "Kenya eClaims MedicationDispense", nil},
		{"ke-eclaims-paymentnotice", "PaymentNotice", "Kenya eClaims PaymentNotice", nil},
	}

	for _, it := range items {
		els := it.elements
		if els == nil {
			els = map[string]ElementConstraint{}
		}
		var slices map[string]map[string]SliceDefinition
		if it.res == "Patient" {
			slices = map[string]map[string]SliceDefinition{
				"Patient.identifier": patientIdentifierSlices(),
			}
		}
		r.RegisterProfile(&ProfileDefinition{
			ID:             it.id,
			Guide:          GuideEClaims,
			Version:        "0.1.0",
			ResourceType:   it.res,
			CanonicalURL:   "https://fhir.dha.go.ke/claims/StructureDefinition/" + it.id,
			Title:          it.title,
			Kind:           "resource",
			BaseDefinition: "http://hl7.org/fhir/StructureDefinition/" + it.res,
			Elements:       els,
			Slices:         slices,
		})
	}
}

func registerKPSProfiles(r *Registry) {
	items := []struct {
		id, res, title string
		elements       map[string]ElementConstraint
	}{
		{"ke-kps-patient", "Patient", "Kenya Patient Summary Patient", map[string]ElementConstraint{
			"Patient.identifier": {Path: "Patient.identifier", Min: 1, Max: "*", Types: []string{"Identifier"}, Slices: patientIdentifierSlices()},
			"Patient.name":       {Path: "Patient.name", Min: 1, Max: "*", Types: []string{"HumanName"}},
			"Patient.gender":     {Path: "Patient.gender", Min: 1, Max: "1", Types: []string{"code"}, BindingValueSet: "https://fhir.dha.go.ke/terminology/ValueSet/administrative-gender-vs", BindingStrength: "required"},
			"Patient.birthDate":  {Path: "Patient.birthDate", Min: 1, Max: "1", Types: []string{"date"}},
		}},
		{"ke-kps-condition", "Condition", "Kenya Patient Summary Condition", map[string]ElementConstraint{
			"Condition.code":    {Path: "Condition.code", Min: 1, Max: "1", Types: []string{"CodeableConcept"}},
			"Condition.subject": {Path: "Condition.subject", Min: 1, Max: "1", Types: []string{"Reference"}},
		}},
		{"ke-kps-allergy-intolerance", "AllergyIntolerance", "Kenya Patient Summary AllergyIntolerance", map[string]ElementConstraint{
			"AllergyIntolerance.code":    {Path: "AllergyIntolerance.code", Min: 1, Max: "1", Types: []string{"CodeableConcept"}},
			"AllergyIntolerance.patient": {Path: "AllergyIntolerance.patient", Min: 1, Max: "1", Types: []string{"Reference"}},
		}},
		{"ke-kps-medication-statement", "MedicationStatement", "Kenya Patient Summary MedicationStatement", nil},
		{"ke-kps-medication-request", "MedicationRequest", "Kenya Patient Summary MedicationRequest", nil},
		{"ke-kps-medication", "Medication", "Kenya Patient Summary Medication", nil},
		{"ke-kps-immunization", "Immunization", "Kenya Patient Summary Immunization", nil},
		{"ke-kps-observation", "Observation", "Kenya Patient Summary Observation", nil},
		{"ke-kps-procedure", "Procedure", "Kenya Patient Summary Procedure", nil},
		{"ke-kps-encounter", "Encounter", "Kenya Patient Summary Encounter", nil},
		{"ke-kps-diagnostic-report", "DiagnosticReport", "Kenya Patient Summary DiagnosticReport", nil},
		{"ke-kps-organization", "Organization", "Kenya Patient Summary Organization", nil},
		{"ke-kps-practitioner", "Practitioner", "Kenya Patient Summary Practitioner", nil},
	}
	for _, it := range items {
		els := it.elements
		if els == nil {
			els = map[string]ElementConstraint{}
		}
		r.RegisterProfile(&ProfileDefinition{
			ID:             it.id,
			Guide:          GuideKPS,
			Version:        "0.1.0",
			ResourceType:   it.res,
			CanonicalURL:   "https://fhir.dha.go.ke/kps/StructureDefinition/" + it.id,
			Title:          it.title,
			Kind:           "resource",
			BaseDefinition: "http://hl7.org/fhir/StructureDefinition/" + it.res,
			Elements:       els,
		})
	}
}

func registerERxProfiles(r *Registry) {
	items := []struct {
		id, res, title string
		elements       map[string]ElementConstraint
	}{
		{"ke-medication-request", "MedicationRequest", "Kenya ePrescription MedicationRequest", map[string]ElementConstraint{
			"MedicationRequest.status":                    {Path: "MedicationRequest.status", Min: 1, Max: "1", Types: []string{"code"}, BindingValueSet: "http://hl7.org/fhir/ValueSet/medicationrequest-status", BindingStrength: "required"},
			"MedicationRequest.intent":                    {Path: "MedicationRequest.intent", Min: 1, Max: "1", Types: []string{"code"}, BindingValueSet: "http://hl7.org/fhir/ValueSet/medicationrequest-intent", BindingStrength: "required"},
			"MedicationRequest.medicationCodeableConcept": {Path: "MedicationRequest.medicationCodeableConcept", Min: 0, Max: "1", Types: []string{"CodeableConcept"}},
			"MedicationRequest.subject":                   {Path: "MedicationRequest.subject", Min: 1, Max: "1", Types: []string{"Reference"}},
		}},
		{"ke-medication-dispense", "MedicationDispense", "Kenya ePrescription MedicationDispense", nil},
		{"ke-medication-administration", "MedicationAdministration", "Kenya ePrescription MedicationAdministration", nil},
		{"ke-medication-statement", "MedicationStatement", "Kenya ePrescription MedicationStatement", nil},
		{"ke-medication", "Medication", "Kenya ePrescription Medication", nil},
		{"ke-allergy-intolerance", "AllergyIntolerance", "Kenya ePrescription AllergyIntolerance", nil},
		{"ke-encounter", "Encounter", "Kenya ePrescription Encounter", nil},
		{"ke-episode-of-care", "EpisodeOfCare", "Kenya ePrescription EpisodeOfCare", nil},
		{"ke-provenance", "Provenance", "Kenya ePrescription Provenance", nil},
	}
	for _, it := range items {
		els := it.elements
		if els == nil {
			els = map[string]ElementConstraint{}
		}
		r.RegisterProfile(&ProfileDefinition{
			ID:             it.id,
			Guide:          GuideERx,
			Version:        "0.1.0",
			ResourceType:   it.res,
			CanonicalURL:   "https://fhir.dha.go.ke/erx/StructureDefinition/" + it.id,
			Title:          it.title,
			Kind:           "resource",
			BaseDefinition: "http://hl7.org/fhir/StructureDefinition/" + it.res,
			Elements:       els,
		})
	}
}

func registerEMSProfiles(r *Registry) {
	items := []struct {
		id, res, title string
		elements       map[string]ElementConstraint
	}{
		{"em-incident-encounter", "Encounter", "Kenya EMS Incident Encounter", map[string]ElementConstraint{
			"Encounter.status":  {Path: "Encounter.status", Min: 1, Max: "1", Types: []string{"code"}, BindingValueSet: "http://hl7.org/fhir/ValueSet/encounter-status", BindingStrength: "required"},
			"Encounter.class":   {Path: "Encounter.class", Min: 1, Max: "1", Types: []string{"Coding"}},
			"Encounter.subject": {Path: "Encounter.subject", Min: 1, Max: "1", Types: []string{"Reference"}},
		}},
		{"em-poc-encounter", "Encounter", "Kenya EMS Point-of-Care Encounter", nil},
		{"em-triage-acuity-observation", "Observation", "Kenya EMS Triage Acuity Observation", map[string]ElementConstraint{
			"Observation.status":  {Path: "Observation.status", Min: 1, Max: "1", Types: []string{"code"}, BindingValueSet: "http://hl7.org/fhir/ValueSet/observation-status", BindingStrength: "required"},
			"Observation.code":    {Path: "Observation.code", Min: 1, Max: "1", Types: []string{"CodeableConcept"}},
			"Observation.subject": {Path: "Observation.subject", Min: 1, Max: "1", Types: []string{"Reference"}},
		}},
		{"em-vital-signs-observation", "Observation", "Kenya EMS Vital Signs Observation", nil},
		{"em-procedure", "Procedure", "Kenya EMS Procedure", nil},
		{"em-medication-administration", "MedicationAdministration", "Kenya EMS Medication Administration", nil},
		{"em-destination-facility", "Location", "Kenya EMS Destination Facility", nil},
		{"em-scene-location", "Location", "Kenya EMS Scene Location", nil},
		{"em-responder-unit-location", "Location", "Kenya EMS Responder Unit Location", nil},
		{"em-allergy-intolerance", "AllergyIntolerance", "Kenya EMS AllergyIntolerance", nil},
		{"em-diagnostic-report", "DiagnosticReport", "Kenya EMS DiagnosticReport", nil},
	}
	for _, it := range items {
		els := it.elements
		if els == nil {
			els = map[string]ElementConstraint{}
		}
		r.RegisterProfile(&ProfileDefinition{
			ID:             it.id,
			Guide:          GuideEMS,
			Version:        "1.0.0",
			ResourceType:   it.res,
			CanonicalURL:   "https://fhir.dha.go.ke/ems/StructureDefinition/" + it.id,
			Title:          it.title,
			Kind:           "resource",
			BaseDefinition: "http://hl7.org/fhir/StructureDefinition/" + it.res,
			Elements:       els,
		})
	}
}

func registerNCCPProfiles(r *Registry) {
	items := []struct {
		id, res, title string
		elements       map[string]ElementConstraint
	}{
		{"nccp-oncology-claim", "Claim", "Kenya NCCP Oncology Claim", map[string]ElementConstraint{
			"Claim.status":   {Path: "Claim.status", Min: 1, Max: "1", Types: []string{"code"}, BindingValueSet: "http://hl7.org/fhir/ValueSet/fm-status", BindingStrength: "required"},
			"Claim.type":     {Path: "Claim.type", Min: 1, Max: "1", Types: []string{"CodeableConcept"}},
			"Claim.use":      {Path: "Claim.use", Min: 1, Max: "1", Types: []string{"code"}, BindingValueSet: "http://hl7.org/fhir/ValueSet/claim-use", BindingStrength: "required"},
			"Claim.patient":  {Path: "Claim.patient", Min: 1, Max: "1", Types: []string{"Reference"}},
			"Claim.created":  {Path: "Claim.created", Min: 1, Max: "1", Types: []string{"dateTime"}},
			"Claim.provider": {Path: "Claim.provider", Min: 1, Max: "1", Types: []string{"Reference"}},
			"Claim.priority": {Path: "Claim.priority", Min: 1, Max: "1", Types: []string{"CodeableConcept"}},
		}},
		{"nccp-oncology-claim-response", "ClaimResponse", "Kenya NCCP Oncology ClaimResponse", nil},
		{"nccp-oncology-diagnosis-condition", "Condition", "Kenya NCCP Oncology Diagnosis Condition", map[string]ElementConstraint{
			"Condition.code":    {Path: "Condition.code", Min: 1, Max: "1", Types: []string{"CodeableConcept"}},
			"Condition.subject": {Path: "Condition.subject", Min: 1, Max: "1", Types: []string{"Reference"}},
		}},
		{"nccp-chemotherapy-medication-request", "MedicationRequest", "Kenya NCCP Chemotherapy MedicationRequest", nil},
		{"nccp-tnm-staging-observation", "Observation", "Kenya NCCP TNM Staging Observation", nil},
		{"nccp-performance-status-observation", "Observation", "Kenya NCCP Performance Status Observation", nil},
		{"nccp-body-surface-area-observation", "Observation", "Kenya NCCP Body Surface Area Observation", nil},
		{"nccp-oncology-encounter", "Encounter", "Kenya NCCP Oncology Encounter", nil},
		{"nccp-oncology-careplan", "CarePlan", "Kenya NCCP Oncology CarePlan", nil},
		{"nccp-radiotherapy-care-plan", "CarePlan", "Kenya NCCP Radiotherapy CarePlan", nil},
		{"nccp-radiotherapy-treatment-procedure", "Procedure", "Kenya NCCP Radiotherapy Treatment Procedure", nil},
	}
	for _, it := range items {
		els := it.elements
		if els == nil {
			els = map[string]ElementConstraint{}
		}
		r.RegisterProfile(&ProfileDefinition{
			ID:             it.id,
			Guide:          GuideNCCP,
			Version:        "1.0.0",
			ResourceType:   it.res,
			CanonicalURL:   "https://fhir.dha.go.ke/nccp/StructureDefinition/" + it.id,
			Title:          it.title,
			Kind:           "resource",
			BaseDefinition: "http://hl7.org/fhir/StructureDefinition/" + it.res,
			Elements:       els,
		})
	}
}
