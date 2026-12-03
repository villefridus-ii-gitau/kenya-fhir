package routes

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/villefridus-ii-gitau/kenya-fhir/internal/suggest"
	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
)

// PredefinedPack returns a ready-to-import RoutePack for a Kenya DHA guide
// ("core", "eclaims", "kps", "erx", "ems", "nccp") or "all" for all six guides.
func PredefinedPack(name string) (*RoutePack, error) {
	key := strings.ToLower(strings.TrimSpace(name))
	if key == "all" {
		combined := &RoutePack{
			Name:        "all",
			Description: "All predefined Kenya DHA FHIR R4 domain routes across Core, eClaims, KPS, eRx, EMS, and NCCP",
		}
		for _, p := range AllPredefinedPacks() {
			combined.Routes = append(combined.Routes, p.Routes...)
		}
		return combined, nil
	}

	available := []string{"all"}
	for _, p := range AllPredefinedPacks() {
		if p.Name == key {
			return p, nil
		}
		available = append(available, p.Name)
	}
	return nil, fmt.Errorf("unknown predefined route pack %q (available: %s)%s",
		name, strings.Join(available, ", "), suggest.Hint(name, available))
}

// AllPredefinedPacks returns one predefined RoutePack for each of the six Kenya DHA guides.
func AllPredefinedPacks() []*RoutePack {
	return []*RoutePack{
		{
			Name:        "core",
			Description: "Kenya Core (ke.fhir.core v1.0.0) patient transformation and validation routes",
			Routes: []RouteSpec{
				{
					ID:               "core.patient.to_fhir",
					Method:           http.MethodPost,
					Path:             "/v1/core/patients",
					Guide:            profiles.GuideCore,
					Version:          "1.0.0",
					Profile:          "kenya-core-patient",
					Mapping:          "patient_mapping",
					Mode:             ModeToFHIR,
					SourceTable:      "patients",
					ExpectedResource: "Patient",
					Description:      "Transform and validate an application patient record to a Kenya Core Patient",
				},
				{
					ID:               "core.patient.from_fhir",
					Method:           http.MethodPost,
					Path:             "/v1/core/patients/reverse",
					Guide:            profiles.GuideCore,
					Version:          "1.0.0",
					Profile:          "kenya-core-patient",
					Mapping:          "patient_mapping",
					Mode:             ModeFromFHIR,
					ExpectedResource: "Patient",
					Description:      "Reverse-map a Kenya Core Patient FHIR resource back to application fields",
				},
				{
					ID:               "core.patient.validate",
					Method:           http.MethodPost,
					Path:             "/v1/core/patients/validate",
					Guide:            profiles.GuideCore,
					Version:          "1.0.0",
					Profile:          "kenya-core-patient",
					Mode:             ModeValidate,
					ExpectedResource: "Patient",
					Description:      "Validate a FHIR Patient resource against Kenya Core Patient constraints",
				},
			},
		},
		{
			Name:        "eclaims",
			Description: "Kenya eClaims (ke.fhir.eclaims v0.1.0) claim transformation and validation routes",
			Routes: []RouteSpec{
				{
					ID:               "eclaims.claim.to_fhir",
					Method:           http.MethodPost,
					Path:             "/v1/eclaims/claims",
					Guide:            profiles.GuideEClaims,
					Version:          "0.1.0",
					Profile:          "ke-eclaims-claim",
					Mapping:          "eclaims_claim",
					Mode:             ModeToFHIR,
					SourceTable:      "claims",
					ExpectedResource: "Claim",
					Description:      "Transform and validate a claim record to a Kenya eClaims Claim",
				},
				{
					ID:               "eclaims.claim.validate",
					Method:           http.MethodPost,
					Path:             "/v1/eclaims/claims/validate",
					Guide:            profiles.GuideEClaims,
					Version:          "0.1.0",
					Profile:          "ke-eclaims-claim",
					Mode:             ModeValidate,
					ExpectedResource: "Claim",
					Description:      "Validate a FHIR Claim resource against Kenya eClaims",
				},
			},
		},
		{
			Name:        "kps",
			Description: "Kenya Patient Summary (ke.fhir.patient-summary v0.1.0) condition routes",
			Routes: []RouteSpec{
				{
					ID:               "kps.condition.to_fhir",
					Method:           http.MethodPost,
					Path:             "/v1/kps/conditions",
					Guide:            profiles.GuideKPS,
					Version:          "0.1.0",
					Profile:          "ke-kps-condition",
					Mapping:          "kps_condition",
					Mode:             ModeToFHIR,
					SourceTable:      "conditions",
					ExpectedResource: "Condition",
					Description:      "Transform and validate a diagnosis record to a Kenya Patient Summary Condition",
				},
				{
					ID:               "kps.condition.validate",
					Method:           http.MethodPost,
					Path:             "/v1/kps/conditions/validate",
					Guide:            profiles.GuideKPS,
					Version:          "0.1.0",
					Profile:          "ke-kps-condition",
					Mode:             ModeValidate,
					ExpectedResource: "Condition",
					Description:      "Validate a FHIR Condition resource against Kenya Patient Summary",
				},
			},
		},
		{
			Name:        "erx",
			Description: "Kenya ePrescription (ke.fhir.eprescription v0.1.0) prescription routes",
			Routes: []RouteSpec{
				{
					ID:               "erx.medication_request.to_fhir",
					Method:           http.MethodPost,
					Path:             "/v1/erx/medication-requests",
					Guide:            profiles.GuideERx,
					Version:          "0.1.0",
					Profile:          "ke-medication-request",
					Mapping:          "erx_medication_request",
					Mode:             ModeToFHIR,
					SourceTable:      "prescriptions",
					ExpectedResource: "MedicationRequest",
					Description:      "Transform and validate a prescription record to a Kenya ePrescription MedicationRequest",
				},
				{
					ID:               "erx.medication_request.validate",
					Method:           http.MethodPost,
					Path:             "/v1/erx/medication-requests/validate",
					Guide:            profiles.GuideERx,
					Version:          "0.1.0",
					Profile:          "ke-medication-request",
					Mode:             ModeValidate,
					ExpectedResource: "MedicationRequest",
					Description:      "Validate a FHIR MedicationRequest against Kenya ePrescription",
				},
			},
		},
		{
			Name:        "ems",
			Description: "Kenya Emergency (fhir.kenyaEmergencyIG v1.0.0) incident encounter routes",
			Routes: []RouteSpec{
				{
					ID:               "ems.incident.to_fhir",
					Method:           http.MethodPost,
					Path:             "/v1/ems/incidents",
					Guide:            profiles.GuideEMS,
					Version:          "1.0.0",
					Profile:          "em-incident-encounter",
					Mapping:          "ems_incident_encounter",
					Mode:             ModeToFHIR,
					SourceTable:      "incidents",
					ExpectedResource: "Encounter",
					Description:      "Transform and validate an EMS incident record to a Kenya EMS Incident Encounter",
				},
				{
					ID:               "ems.incident.validate",
					Method:           http.MethodPost,
					Path:             "/v1/ems/incidents/validate",
					Guide:            profiles.GuideEMS,
					Version:          "1.0.0",
					Profile:          "em-incident-encounter",
					Mode:             ModeValidate,
					ExpectedResource: "Encounter",
					Description:      "Validate a FHIR Encounter against Kenya EMS",
				},
			},
		},
		{
			Name:        "nccp",
			Description: "Kenya NCCP Oncology (ke.fhir.nccp v1.0.0) claim routes",
			Routes: []RouteSpec{
				{
					ID:               "nccp.oncology_claim.to_fhir",
					Method:           http.MethodPost,
					Path:             "/v1/nccp/oncology-claims",
					Guide:            profiles.GuideNCCP,
					Version:          "1.0.0",
					Profile:          "nccp-oncology-claim",
					Mapping:          "nccp_oncology_claim",
					Mode:             ModeToFHIR,
					SourceTable:      "oncology_claims",
					ExpectedResource: "Claim",
					Description:      "Transform and validate an oncology claim record to a Kenya NCCP Oncology Claim",
				},
				{
					ID:               "nccp.oncology_claim.validate",
					Method:           http.MethodPost,
					Path:             "/v1/nccp/oncology-claims/validate",
					Guide:            profiles.GuideNCCP,
					Version:          "1.0.0",
					Profile:          "nccp-oncology-claim",
					Mode:             ModeValidate,
					ExpectedResource: "Claim",
					Description:      "Validate a FHIR Claim against Kenya NCCP Oncology",
				},
			},
		},
	}
}

// BuiltinAdapterRoutes returns descriptors for the core HTTP API endpoints
// registered on every api.Server instance.
func BuiltinAdapterRoutes() []RouteSpec {
	return []RouteSpec{
		{ID: "builtin.health", Method: http.MethodGet, Path: PathHealth, Description: "Service health status"},
		{ID: "builtin.guides", Method: http.MethodGet, Path: PathGuides, Description: "List all six Kenya DHA Implementation Guides"},
		{ID: "builtin.profiles", Method: http.MethodGet, Path: PathProfiles, Description: "List DHA profiles (optional ?guide= filter)"},
		{ID: "builtin.mappings.list", Method: http.MethodGet, Path: PathMappings, Description: "List registered mapping specs"},
		{ID: "builtin.mappings.register", Method: http.MethodPost, Path: PathMappings, Description: "Register a YAML/JSON mapping spec"},
		{ID: "builtin.routes.list", Method: http.MethodGet, Path: PathRoutes, Description: "List built-in and imported predefined routes"},
		{ID: "builtin.routes.import", Method: http.MethodPost, Path: PathRoutesImport, Description: "Import a predefined guide pack or custom RoutePack"},
		{ID: "builtin.transform.to_fhir", Method: http.MethodPost, Path: PathToFHIR, Mode: ModeToFHIR, Description: "Transform an application record to FHIR R4"},
		{ID: "builtin.transform.from_fhir", Method: http.MethodPost, Path: PathFromFHIR, Mode: ModeFromFHIR, Description: "Reverse-map a FHIR R4 resource to application fields"},
		{ID: "builtin.validate", Method: http.MethodPost, Path: PathValidate, Mode: ModeValidate, Description: "Validate a FHIR R4 resource or Bundle"},
		{ID: "builtin.bundle", Method: http.MethodPost, Path: PathBundle, Mode: ModeBundle, Description: "Compose and validate a FHIR R4 Bundle"},
		{ID: "builtin.structuremap", Method: http.MethodGet, Path: PathStructureMap, Description: "Export a mapping as a FHIR R4 StructureMap"},
		{ID: "builtin.verify.run", Method: http.MethodPost, Path: PathVerifyRun, Description: "Run an API expectation verification suite against user data"},
	}
}
