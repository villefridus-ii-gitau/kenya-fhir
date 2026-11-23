# kenya-fhir — Kenya DHA FHIR R4 Integration SDK

A database-agnostic, framework-agnostic, bidirectional **FHIR R4 Transformation, Validation, and Exchange SDK** supporting all six Kenya Digital Health Agency (DHA) Implementation Guides:

| Module | Official Package (`package.json`) | Version | Status | Build Maturity | Canonical Base URL |
|---|---|---|---|---|---|
| `core` | `ke.fhir.core` | `1.0.0` | `active` | `ci-local-build` | `https://fhir.dha.go.ke/core` |
| `eclaims` | `ke.fhir.eclaims` (alias `fhir.kenyaClaimsIG`) | `0.1.0` | `draft` | `ci-local-build` | `https://fhir.dha.go.ke/claims` |
| `kps` | `ke.fhir.patient-summary` (alias `ke.fhir.kps`) | `0.1.0` | `draft` | `ci-local-build` | `https://fhir.dha.go.ke/kps` |
| `erx` | `ke.fhir.eprescription` (alias `ke.fhir.erx`) | `0.1.0` | `draft` | `ci-local-build` | `https://fhir.dha.go.ke/erx` |
| `ems` | `fhir.kenyaEmergencyIG` (alias `ke.fhir.ems`) | `1.0.0` | `active` | `ci-local-build` | `https://fhir.dha.go.ke/ems` |
| `nccp` | `ke.fhir.nccp` | `1.0.0` | `active` | `ci-local-build` | `https://fhir.dha.go.ke/nccp` |

## Architecture Overview

- **Mode A (Data transformation only)**: Pass plain objects, maps, or JSON from any database or framework (`PostgreSQL`, `MySQL`, `MongoDB`, `Django`, `Go`, `Kotlin`, REST APIs) with zero database credentials or ORM coupling.
- **Mode B (Managed integration)**: Optional pluggable connectors in [`sources/sql`](sources/sql/sql.go), [`sources/nosql`](sources/nosql/nosql.go), and [`sources/generic`](sources/generic/generic.go) provide schema discovery (`DiscoverSchema`), paginated reads, streaming, and incremental change tracking, paired with [`exchange`](exchange/client.go) for stage-gated (`sandbox`, `integration`, `certification`, `production`), idempotent, rate-limited HIE/SHA submission with PHI-redacted audit logs.
- **Interoperable Mappings**: Author concise YAML/JSON mappings validated against [`examples/schemas/mapping-spec.schema.json`](examples/schemas/mapping-spec.schema.json), or import/export HL7 FHIR R4 `StructureMap` resources.
- **Official Package Auditing**: [`profiles.PackageManager`](profiles/package_manager.go) fetches DHA `package.tgz` archives, verifies pinned SHA-256 checksums, tracks `status` + `notForPublication`, and reports upstream canonical URL mismatches without silently modifying official definitions.
- **Predefined Routes & DB Verification**: Import typo-free predefined routes via [`routes`](routes/predefined.go) / `api.Mount`, and verify real PostgreSQL, MySQL, SQLite, or CSV records against expected FHIR outputs via [`verify`](verify/runner.go) (`kenya-fhir verify`).

## Quick Start

### 1. Build CLI & Run Tests

```bash
# Run all Go unit, integration, and Example* tests
go vet ./...
go test -race -cover ./...

# Build the CLI binary
go build -o bin/kenya-fhir ./cli

# Inspect the six Kenya DHA Implementation Guides
./bin/kenya-fhir guides
```

### 2. Transform & Validate from CLI

```bash
# Transform a plain patient JSON record into Kenya Core Patient FHIR R4 JSON
./bin/kenya-fhir to-fhir \
  --guide core \
  --mappings ./examples/mappings \
  --mapping patient_mapping \
  --input ./examples/sample_patient.json

# Validate a valid Kenya Core Patient (exit code 0)
./bin/kenya-fhir validate \
  --guide core \
  --profile kenya-core-patient \
  --input ./examples/data/valid_patient_fhir.json

# Validate an invalid Patient (exit code 2 with detailed validation issues)
./bin/kenya-fhir validate \
  --guide core \
  --profile kenya-core-patient \
  --input ./examples/data/invalid_patient_fhir.json

# Start the HTTP REST API & Studio UI on :8080
./bin/kenya-fhir serve --addr :8080 --mappings ./examples/mappings
```

### 3. Go SDK

```go
adapter, err := kenyafhir.NewAdapter(kenyafhir.Config{
    Guide:            kenyafhir.GuideCore,
    Version:          "1.0.0",
    MappingsDir:      "./examples/mappings",
    StrictValidation: true,
})
res, err := adapter.ToFHIR("patient_mapping", record)
appData, err := adapter.FromFHIR("patient_mapping", res.Resource)
```

Runnable Go examples:
- `go run ./examples/go/mode_a_transform`
- `go run ./examples/go/schema_validation`
- `go run ./examples/go/mode_b_managed`

### 4. Python SDK

```python
from kenya_fhir import FHIRAdapter

adapter = FHIRAdapter(
    guide="core",
    version="1.0.0",
    mappings="./examples/mappings",
    strict=True,
)
fhir_patient = adapter.to_fhir("patient_mapping", patient)
app_data = adapter.from_fhir("patient_mapping", fhir_patient)
```

Run Python tests & quickstart:

```bash
cd sdk/python && PYTHONPATH=. python3 -m unittest discover -s tests -v
cd ../.. && PYTHONPATH=sdk/python python3 examples/python/quickstart.py
```

### 5. TypeScript SDK

```bash
node --test sdk/typescript/index.test.ts
```

## Documentation & Examples

- [Architecture & Package Map](docs/architecture.md)
- [Declarative Mapping Guide](docs/mapping-guide.md)
- [Schema & Conformance Validation Guide](docs/schema-validation.md)
- [CLI & HTTP REST API Reference](docs/api-and-cli.md)
- [Predefined Routes & Database Verification Guide](docs/routes-and-testing.md)
- [Go, Python & TypeScript SDK Guide](docs/sdks.md)
- [Mapping Spec JSON Schema](examples/schemas/mapping-spec.schema.json)
- [Sample Mappings](examples/mappings/) and [Sample Payloads & Validation Fixtures](examples/data/)
