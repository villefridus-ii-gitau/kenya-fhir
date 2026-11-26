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

The SDK embeds the complete archives for these six guides. They contain **139 resource profiles** for FHIR R4 4.0.1, together with their published extensions, ValueSets and CodeSystems. The versions above are pinned. Inspect `ValidationResult.Issues` for errors and publication notices, including the draft status of eClaims, KPS and eRx. [DHA implementation guides](https://fhir.dha.go.ke/ig/core/)

## Reuse in an application

Prepare the guide dependencies once on the build or deployment host. The installer checks the SHA-256 digest of all 16 locked releases, including HL7 R4 core and DICOM, before extraction. Give the running service read-only access to the prepared directory. Validation runs locally.

```bash
python3 scripts/prepare_fhir_packages.py .dha-cache/hl7
export KENYA_FHIR_PACKAGE_CACHE="$PWD/.dha-cache/hl7"
go build -o bin/kenya-fhir ./cli
```

The shipped Patient mapping takes `patient_id` and `sha_number` separately. Supply an actual SHA identifier in `sha_number` when adapting a hospital schema. [Patient mapping](examples/mappings/patient_mapping.yaml)

Create one adapter per application configuration and reuse it across requests. Each guide loads on first use and retains its compiled definitions. Use `StrictValidation: true` in Go, `strict=True` in Python, or `serve --strict` for the HTTP service. A report with `dependency_mode: "pinned-cache"` used the installed dependencies. The engine’s production Bundle exchange requires this configuration. [Conformance and dependency setup](docs/schema-validation.md)

The standalone server binds to loopback by default. An external listener requires TLS and a bearer token. When mounting the Go handler, the host application owns authentication, user permissions and TLS. Production HIE/SHA credentials, authorization and DHA certification apply to the deployed integration. [HTTP configuration](docs/api-and-cli.md) · [DHA certification](https://certification.dha.go.ke/regulatory-guide)

## Architecture Overview

- **Mode A (Data transformation only)**: Pass plain objects, maps, or JSON from any database or framework (`PostgreSQL`, `MySQL`, `MongoDB`, `Django`, `Go`, `Kotlin`, REST APIs) with zero database credentials or ORM coupling.
- **Mode B (Managed integration)**: Optional pluggable connectors in [`sources/sql`](sources/sql/sql.go), [`sources/nosql`](sources/nosql/nosql.go), and [`sources/generic`](sources/generic/generic.go) provide schema discovery (`DiscoverSchema`), paginated reads, streaming, and incremental change tracking, paired with [`exchange`](exchange/client.go) for stage-gated (`sandbox`, `integration`, `certification`, `production`), idempotent, rate-limited HIE/SHA submission with PHI-redacted audit logs.
- **Interoperable Mappings**: Author concise YAML/JSON mappings validated against [`examples/schemas/mapping-spec.schema.json`](examples/schemas/mapping-spec.schema.json), or import/export HL7 FHIR R4 `StructureMap` resources.
- **Official Package Auditing**: [`profiles.PackageManager`](profiles/package_manager.go) fetches DHA `package.tgz` archives, verifies pinned SHA-256 checksums, tracks `status` + `notForPublication`, and reports upstream canonical URL mismatches without silently modifying official definitions.
- **Predefined Routes & DB Verification**: Import typo-free predefined routes via [`routes`](routes/predefined.go) / `api.Mount`, and verify real PostgreSQL, MySQL, SQLite, or CSV records against expected FHIR outputs via [`verify`](verify/runner.go) (`kenya-fhir verify`).
- **Misuse-tolerant API**: Misspelled guide IDs, aliases, profiles, route packs, mapping names, transform names, ConceptMaps and exchange stages produce actionable `did you mean` errors instead of silent fallbacks. Nil specs, nil/zero-value registries and connectors (including typed-nil interface values), invalid Bundle options and malformed HTTP mount prefixes return errors instead of panicking. The Go, Python and TypeScript SDKs share this behavior.

## Quick Start

### 1. Build CLI & Run Tests

The module specifies Go 1.27.4. The pinned package cache uses approximately 601 MiB of disk space for these releases and can be shared read-only by several processes.

```bash
# Run all Go unit, integration, and Example* tests
go vet ./...
go test -race -p 1 ./...
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...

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
./bin/kenya-fhir serve --addr 127.0.0.1:8080 --mappings ./examples/mappings
```

### 3. Go SDK

Import the root package to call functions directly — no adapter, CLI or mapping file is required for a one-off transformation:

```go
import kenyafhir "github.com/kenya-fhir/kenya-fhir"

res, err := kenyafhir.Transform(mappingYAML, record, kenyafhir.WithGuide(kenyafhir.GuideCore))
appData, err := kenyafhir.FromFHIR(mappingYAML, res.Resource)
report, err := kenyafhir.ValidateJSON(fhirJSON)
```

`TransformJSON`, `TransformFile`, `Validate`, `ComposeBundle`, `ParseMapping` and `ToOperationOutcome` are available from the same import. Long-running services should create one adapter and reuse it:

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

The `sdk/go` facade remains available for existing integrations. Runnable Go examples:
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
export KENYA_FHIR_CLI="$PWD/bin/kenya-fhir"
PYTHONPATH=sdk/python python3 -m unittest discover -s sdk/python/tests -v
PYTHONPATH=sdk/python python3 examples/python/quickstart.py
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

## Guide attribution

The six archives in `profiles/packages` are distributed as published by the Digital Health Agency, Kenya. The ePrescription guide is © 2025+ Digital Health Agency, Kenya and licensed under CC BY 4.0. The SDK’s eRx mapping and synthetic fixture adapt the publisher’s examples. Kenya Pharmacy and Poisons Board terminology distributed through Open Concept Lab has separate terms. [Kenya ePrescription guide and notices](https://fhir.dha.go.ke/ig/erx/) · [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/)

The Core, eClaims, KPS, EMS and NCCP package manifests declare CC0 1.0. Individual third-party terminologies retain their own notices. [DHA guide directory](https://fhir.dha.go.ke/ig/core/) · [CC0 1.0](https://creativecommons.org/publicdomain/zero/1.0/)
