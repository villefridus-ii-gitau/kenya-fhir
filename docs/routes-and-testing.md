# Predefined routes and verification (avoid typos, test real data)

Two conveniences for people building real integrations:

1. **Predefined routes** — ready-made HTTP paths, methods, profiles, mappings
   and expected resource types. You refer to them by a short ID instead of
   hand-typing URLs.
2. **Verification** — run *your own* records (database or CSV/JSON) through
   those routes and check that the FHIR output matches what you expect.

New words? See the [glossary](glossary.md).

---

## Why use a predefined route?

Without them, your service must remember all of this for each endpoint:

```text
method + path + guide + version + profile + mapping + validation mode
```

A predefined route bundles those details. Importing `"all"` gives you 13 paths
covering the six guides; you can also import only `"core"` or `"eclaims"`.

| Route ID | Method & path | Guide | Mapping | Expected resource |
|---|---|---|---|---|
| `core.patient.to_fhir` | `POST /v1/core/patients` | core | `patient_mapping` | Patient |
| `core.patient.from_fhir` | `POST /v1/core/patients/reverse` | core | `patient_mapping` | Patient |
| `core.patient.validate` | `POST /v1/core/patients/validate` | core | — | Patient |
| `eclaims.claim.to_fhir` | `POST /v1/eclaims/claims` | eclaims | `eclaims_claim` | Claim |
| `eclaims.claim.validate` | `POST /v1/eclaims/claims/validate` | eclaims | — | Claim |
| `kps.condition.to_fhir` | `POST /v1/kps/conditions` | kps | `kps_condition` | Condition |
| `kps.condition.validate` | `POST /v1/kps/conditions/validate` | kps | — | Condition |
| `erx.medication_request.to_fhir` | `POST /v1/erx/medication-requests` | erx | `erx_medication_request` | MedicationRequest |
| `erx.medication_request.validate` | `POST /v1/erx/medication-requests/validate` | erx | — | MedicationRequest |
| `ems.incident.to_fhir` | `POST /v1/ems/incidents` | ems | `ems_incident_encounter` | Encounter |
| `ems.incident.validate` | `POST /v1/ems/incidents/validate` | ems | — | Encounter |
| `nccp.oncology_claim.to_fhir` | `POST /v1/nccp/oncology-claims` | nccp | `nccp_oncology_claim` | Claim |
| `nccp.oncology_claim.validate` | `POST /v1/nccp/oncology-claims/validate` | nccp | — | Claim |

If a caller mistypes a path, the 404 response includes a suggestion, e.g.
`POST /v1/core/patints` → `"suggestion": "/v1/core/patients"`.

---

## Import routes

### Go

```go
mux := http.NewServeMux()
srv, err := kenyafhir.MountRoutes(mux, adapter, kenyafhir.MountOptions{
    Prefix:           "/api/fhir",           // optional URL prefix
    PredefinedGuides: []string{"all"},       // or {"core", "eclaims"}
})
```

Pass an invalid prefix such as `"{bad"` and `MountRoutes` returns an error
instead of panicking.

### CLI / HTTP

```bash
# List what is available
./bin/kenya-fhir routes --pack all

# Start a server with all domain routes already imported
./bin/kenya-fhir serve --addr 127.0.0.1:8080 --mappings ./examples/mappings --routes all

# Import at runtime (server must be started with --allow-config-writes)
curl -X POST http://localhost:8080/v1/routes/import \
  -H 'Content-Type: application/json' \
  -d '{"pack":"all"}'
```

A mistyped pack (`"coree"`) returns `did you mean "core"?`.

### Python and TypeScript

```python
adapter.list_routes()
adapter.import_routes("all")
result = adapter.call_route("core.patient.to_fhir", patient)
```

```ts
await client.listRoutes();
await client.importRoutes({ pack: 'all' });
const result = await client.callRoute('core.patient.to_fhir', patient);
```

Both SDKs suggest a correction when a route ID is mistyped.

### Your own routes

Write a YAML or JSON route pack (see
[`examples/routes/kenya_hospital_routes.yaml`](../examples/routes/kenya_hospital_routes.yaml))
and load it with `RoutesFile`, `srv.ImportRoutesFile(path)` or the
`--routes-file` flag. Validation rejects duplicate IDs, duplicate method+path
pairs, unsupported methods, unsafe paths and unknown guides/profiles — with
suggestions where possible.

---

## Verify your own records

The `verify` command answers: *"When I run my real patient rows through my API,
do I get the FHIR output I expect?"*

It can read from:

| Source | Flag example |
|---|---|
| SQLite | `--db-dialect sqlite --db-dsn ./hospital.db --table patients` |
| PostgreSQL | `--db-dialect postgres --db-dsn "postgres://…" --db-schema public --table patients` |
| MySQL / MariaDB | `--db-dialect mysql --db-dsn "user:pass@tcp(host:3306)/db" --table patients` |
| CSV or JSON file | `--data-file ./examples/data/patients.csv` |
| Inline records in a suite | `records:` inside the YAML file |

It checks `status_code`, `fhir_valid`, `resource_type`, `profile_url`,
`required_paths`, `equals` (with `{{column}}` templates), `contains`,
`expected_error_codes` and `round_trip`. Before reading rows it compares your
mapping's source fields with the discovered columns and emits a schema warning
when a column is missing.

### Quick check against a file or database

```bash
# CSV
./bin/kenya-fhir verify \
  --route core.patient.to_fhir \
  --data-file ./examples/data/patients.csv \
  --round-trip

# SQLite
./bin/kenya-fhir verify \
  --route core.patient.to_fhir \
  --db-dialect sqlite \
  --db-dsn ./hospital.db \
  --table patients \
  --round-trip
```

`--round-trip` also sends the resulting FHIR resource back through the reverse
route and checks that non-empty mapped fields, including nested fields, are
present in the result. Use `reverse_route_id` for a custom forward path.
Equality assertions compare the written value, preserving the digits in JSON
numbers. Use strings for identifiers in portable fixtures.

### A reusable suite

See [`examples/verify/hospital_suite.yaml`](../examples/verify/hospital_suite.yaml):

```yaml
name: hospital_patients_csv_verify
database:
  data_file: ./examples/data/patients.csv
cases:
  - name: Kenya Core Patients from CSV
    route_id: core.patient.to_fhir
    table: patients
    expect:
      status_code: 200
      fhir_valid: true
      resource_type: Patient
      required_paths:
        - resource.id
        - resource.name[0].family
      equals:
        resource.id: "{{patient_id}}"
        resource.gender: "{{gender}}"
      round_trip: true
      reverse_route_id: core.patient.from_fhir
```

Run it:

```bash
./bin/kenya-fhir verify --suite ./examples/verify/hospital_suite.yaml \
  --mappings ./examples/mappings
```

Exit code `0` means every assertion passed, `2` means at least one case failed —
suitable for CI. When a route ID is mistyped, the report suggests the closest
known ID.

### From Go, Python or over HTTP

```go
runner := kenyafhir.NewVerifier(kenyafhir.VerifyOptions{Handler: server, Adapter: adapter})
report, err := runner.RunSuite(ctx, suite)
```

```python
report = adapter.run_verification(suite)
```

```ts
const report = await client.runVerification(suite);
```

Over HTTP, `POST /v1/verify/run` accepts inline records and imported route IDs
(up to 200 records). Database DSNs and arbitrary paths are deliberately CLI-only
inputs. To let the HTTP endpoint read from the adapter's connector, the host
must set `MountOptions.AllowSourceVerification` and declare the table on the
imported route.

For a live remote server, use HTTPS and `verify.Options.BearerToken` (or
`KENYA_FHIR_API_TOKEN` in the CLI). In-process verification needs no server at
all. SQL reads use the schema chosen with `--db-schema`.
