// Package profiles manages the definitions, publication metadata, and official
// HL7 FHIR NPM packages (.tgz) for all six Kenya Digital Health Agency (DHA)
// Implementation Guides:
//
//   - core (ke.fhir.core v1.0.0, active)
//   - eclaims (ke.fhir.eclaims / fhir.kenyaClaimsIG v0.1.0, draft)
//   - kps (ke.fhir.patient-summary v0.1.0, draft)
//   - erx (ke.fhir.eprescription v0.1.0, draft)
//   - ems (fhir.kenyaEmergencyIG v1.0.0, active)
//   - nccp (ke.fhir.nccp v1.0.0, active)
//
// It tracks both IG publication status (active vs draft) and CI/local build maturity
// (notForPublication / file:///ig/output), resolves package-name aliases, verifies
// SHA-256 package checksums via PackageManager, records upstream canonical URL
// mismatches without altering official definitions, and detects breaking profile
// changes across guide upgrades via DiffProfiles.
package profiles
