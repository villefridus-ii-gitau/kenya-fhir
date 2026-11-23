# Predefined Routes & Database Verification Guide

Instead of manually typing HTTP paths, methods, profiles, or mapping names, `kenya-fhir` provides **importable predefined routes** across all six Kenya DHA Implementation Guides and a **database-backed API verification runner** to test your own database records against expected FHIR outputs.

---

## 1. Importing Predefined Routes (Zero Route Typos)

### Predefined Route IDs & Paths

| Route ID | Method & Path | Guide | Mapping | Expected Resource |
|---|---|---|---|---|
| `core.patient.to_fhir` | `POST /v1/core/patients` | `core` | `patient_mapping` | `Patient` |
| `core.patient.from_fhir` | `POST /v1/core/patients/reverse` | `core` | `patient_mapping` | `Patient` |
| `core.patient.validate` | `POST /v1/core/patients/validate` | `core` | — | `Patient` |
| `eclaims.claim.to_fhir` | `POST /v1/eclaims/claims` | `eclaims` | `eclaims_claim` | `Claim` |
| `eclaims.claim.validate` | `POST /v1/eclaims/claims/validate` | `eclaims` | — | `Claim` |
| `kps.condition.to_fhir` | `POST /v1/kps/conditions` | `kps` | `kps_condition` | `Condition` |
| `kps.condition.validate` | `POST /v1/kps/conditions/validate` | `kps` | — | `Condition` |
| `erx.medication_request.to_fhir` | `POST /v1/erx/medication-requests` | `erx` | `erx_medication_request` | `MedicationRequest` |
| `erx.medication_request.validate` | `POST /v1/erx/medication-requests/validate` | `erx` | — | `MedicationRequest` |
| `ems.incident.to_fhir` | `POST /v1/ems/incidents` | `ems` | `ems_incident_encounter` | `Encounter` |
| `ems.incident.validate` | `POST /v1/ems/incidents/validate` | `ems` | — | `Encounter` |
| `nccp.oncology_claim.to_fhir` | `POST /v1/nccp/oncology-claims` | `nccp` | `nccp_oncology_claim` | `Claim` |
| `nccp.oncology_claim.validate` | `POST /v1/nccp/oncology-claims/validate` | `nccp` | — | `Claim` |

### Go: Mount Onto Your `http.ServeMux`

```go
mux := http.NewServeMux()
srv, err := kenyafhir.MountRoutes(mux, adapter, kenyafhir.MountOptions{
    Prefix:           "/api/fhir",
    PredefinedGuides: []string{"all"}, // or specific guides: []string{"core", "eclaims"}
})
```

You can also load custom YAML/JSON route packs (see [`examples/routes/kenya_hospital_routes.yaml`](../examples/routes/kenya_hospital_routes.yaml)) with `RoutesFile` or `srv.ImportRoutesFile(...)`.

If a client mistypes a route (for example `POST /v1/core/patints`), the server responds with `404 Not Found` and a `"suggestion": "/v1/core/patients"` field.

### CLI & HTTP

```bash
# List all built-in and predefined routes
./bin/kenya-fhir routes --pack all

# Serve with predefined routes automatically mounted
./bin/kenya-fhir serve --addr :8080 --mappings ./examples/mappings --routes all

# Or import dynamically over HTTP
curl -X POST http://localhost:8080/v1/routes/import \
  -H 'Content-Type: application/json' \
  -d '{"pack":"all"}'
```

### Python & TypeScript SDKs

- **Python**: `PREDEFINED_ROUTES["core.patient.to_fhir"]`, `adapter.list_routes()`, `adapter.import_routes("all")`, `adapter.call_route("core.patient.to_fhir", record)`.
- **TypeScript**: `PREDEFINED_ROUTES['core.patient.to_fhir']`, `client.listRoutes()`, `client.importRoutes({ pack: 'all' })`, `client.callRoute('core.patient.to_fhir', record)`.

---

## 2. Testing Against Your Database & Expected Outputs (`kenya-fhir verify`)

`verify` connects to **PostgreSQL**, **MySQL/MariaDB**, **SQLite**, or a **CSV/JSON** file, performs a schema pre-flight check against your mapping's source columns, calls the HTTP routes, checks assertions (`status_code`, `fhir_valid`, `resource_type`, `profile_url`, `required_paths`, `equals` with `{{column}}` templates, `contains`, `expected_error_codes`, and `round_trip`), and reports exact error diagnostics.

### Quick Verification Against a Database Table or CSV

```bash
# SQLite
./bin/kenya-fhir verify \
  --route core.patient.to_fhir \
  --db-dialect sqlite \
  --db-dsn ./hospital.db \
  --table patients \
  --round-trip

# PostgreSQL
./bin/kenya-fhir verify \
  --route core.patient.to_fhir \
  --db-dialect postgres \
  --db-dsn "postgres://user:pass@localhost:5432/hospital?sslmode=disable" \
  --db-schema public \
  --table patients \
  --round-trip

# CSV file
./bin/kenya-fhir verify \
  --route core.patient.to_fhir \
  --data-file ./examples/data/patients.csv \
  --round-trip
```

### Verification Suite YAML (`--suite`)

See [`examples/verify/hospital_suite.yaml`](../examples/verify/hospital_suite.yaml):

```bash
./bin/kenya-fhir verify --suite ./examples/verify/hospital_suite.yaml --mappings ./examples/mappings
```

Exit code is `0` when all assertions pass and `2` when any case or row fails (making it CI-ready).
