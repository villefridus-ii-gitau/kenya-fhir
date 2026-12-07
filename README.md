# kenya-fhir — Kenya DHA FHIR R4 Integration SDK

A friendly, database-agnostic toolkit for converting your application's patient,
claim, prescription and other health records into **FHIR R4** resources that
follow the six official Kenya Digital Health Agency (DHA) Implementation Guides,
checking that they are valid, and optionally sending them to a hospital, HIE or
SHA endpoint.

> **New here?** You do not need to know FHIR to start. Think of this library as a
> translator plus a spell-checker: you give it a plain record from your database,
> it produces a standards-shaped health record and tells you whether anything is
> missing or wrong.

---

## The idea in 30 seconds

```text
Your record (plain JSON / Go map / Python dict)
        │
        │  1. a small YAML "mapping" says which field goes where
        ▼
FHIR R4 resource (for example a Patient)
        │
        │  2. the local validator checks it against a Kenya DHA guide
        ▼
Validation result: valid / errors / warnings
        │
        │  3. OPTIONAL: send a Bundle to an HIE/SHA endpoint
        ▼
Exchange response + a privacy-safe audit entry
```

Two ways to work:

| Mode | When to use it | What you need |
|---|---|---|
| **Mode A — transform only** (most people start here) | You already have your own database/ORM and just need FHIR output | A mapping file and this library. No database credentials, no server. |
| **Mode B — managed integration** | You want the library to read the database and submit to an endpoint as well | A source connector (`sql`, `nosql`, `generic`) and optionally an exchange client. |

The Go adapter, CLI and standalone Python SDK validate on the same machine
using local FHIR definitions. The HTTP SDKs send records to the FHIR server
you configure. That server loads its validation definitions locally.

---

## Try it in three commands

These commands use the sample record and mapping included in this repository.

```bash
# 1. Build the command-line tool from this checkout
go build -o bin/kenya-fhir ./cli

# 2. Convert a plain patient record into a Kenya Core Patient resource
./bin/kenya-fhir to-fhir \
  --guide core \
  --mappings ./examples/mappings \
  --mapping patient_mapping \
  --input ./examples/sample_patient.json

# 3. Validate a ready-made FHIR Patient (exit code 0 means valid)
./bin/kenya-fhir validate \
  --guide core \
  --profile kenya-core-patient \
  --input ./examples/data/valid_patient_fhir.json
```

The input record is deliberately simple
([`examples/sample_patient.json`](examples/sample_patient.json)):

```json
{
  "patient_id": "P10023",
  "sha_number": "SHA-900123",
  "full_name": "Jane Wanjiku",
  "birth_date": "1995-06-10",
  "gender": "female"
}
```

The tool prints a `resource` (the FHIR Patient) and a `validation` report. The
report's `valid` field is `true`, and it also carries useful notices such as the
draft status of some guides. See the full walkthrough in
[CLI & HTTP API](docs/api-and-cli.md).

---

## Use it from your program

The Go module is `github.com/villefridus-ii-gitau/kenya-fhir` and requires Go 1.26 or
newer. Pin the release tag or commit used by your application. Python installs
from the checkout or a wheel, and the TypeScript SDK installs from a compiled
npm tarball. See the installation commands in the [SDK guides](docs/sdks.md).

### Go — one function call (best for scripts and tests)

```go
import kenyafhir "github.com/villefridus-ii-gitau/kenya-fhir"

mapping := []byte(`
name: patient_mapping
guide: core
resource: Patient
profile: kenya-core-patient
id_field: patient_id
fields:
  patient_id:
    target: id
  full_name:
    targets:
      - target: name[0].text
      - target: name[0].family
        transform: split_name_family
`)

result, err := kenyafhir.Transform(mapping, map[string]any{
    "patient_id": "P10023",
    "full_name":  "Jane Wanjiku",
})
if err != nil {
    return err
}
fmt.Println(string(result.JSON))
```

Other one-shot helpers are `TransformJSON`, `TransformFile`, `FromFHIR`,
`Validate`, `ValidateJSON`, `ComposeBundle`, `ParseMapping` and
`ToOperationOutcome`.

### Go — one adapter for a long-running service

```go
adapter, err := kenyafhir.NewAdapter(kenyafhir.Config{
    Guide:            kenyafhir.GuideCore,
    Version:          "1.0.0",
    MappingsDir:      "./examples/mappings",
    StrictValidation: true, // return an error on validation failures
})
if err != nil {
    return err
}
result, err := adapter.ToFHIR("patient_mapping", record)
```

Create the adapter once at startup and reuse it. It caches compiled guides and
mappings, and it is safe to call from many goroutines at once. Warm the guides
you need and enable strict validation where your application must reject invalid
records. See [production cache setup](docs/schema-validation.md#3-embedded-definitions-vs-the-pinned-cache).

### Python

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
adapter.close()  # releases the local validator subprocess
```

### TypeScript / JavaScript

```ts
import { KenyaFHIRClient } from '@kenya-fhir/sdk';

const client = new KenyaFHIRClient('http://localhost:8080');
const result = await client.toFHIR('patient_mapping', patient);
const report = await client.validate('core', result.resource, 'kenya-core-patient');
```

Detailed, copy-pasteable guides for every language are in [SDK Guides](docs/sdks.md).

---

## The six supported Kenya DHA guides

Each guide is a set of rules for one health domain. You select one with an ID
such as `core` or `erx`.

| ID | Official package | Version | Status | Canonical base URL |
|---|---|---|---|---|
| `core` | `ke.fhir.core` | `1.0.0` | active | `https://fhir.dha.go.ke/core` |
| `eclaims` | `ke.fhir.eclaims` (alias `fhir.kenyaClaimsIG`) | `0.1.0` **draft** | draft | `https://fhir.dha.go.ke/claims` |
| `kps` | `ke.fhir.patient-summary` (alias `ke.fhir.kps`) | `0.1.0` **draft** | draft | `https://fhir.dha.go.ke/kps` |
| `erx` | `ke.fhir.eprescription` (alias `ke.fhir.erx`) | `0.1.0` **draft** | draft | `https://fhir.dha.go.ke/erx` |
| `ems` | `fhir.kenyaEmergencyIG` (alias `ke.fhir.ems`) | `1.0.0` | active | `https://fhir.dha.go.ke/ems` |
| `nccp` | `ke.fhir.nccp` | `1.0.0` | active | `https://fhir.dha.go.ke/nccp` |

The ePrescription guide is © 2025+ Digital Health Agency, Kenya and licensed
under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). The Core,
eClaims, KPS, EMS and NCCP package manifests declare CC0 1.0. Individual
third-party terminologies keep their own notices. All six guides are shipped
inside the library; [DHA implementation guides](https://fhir.dha.go.ke/ig/core/).

---

## Things every beginner should know

1. **Typos are handled for you.** If you write `coree` instead of `core`, the
   error says `did you mean "core"?`. The same applies to profile names, mapping
   names, route packs, transforms, ConceptMaps, exchange stages and CLI flags.
   Mapping, route-pack and verification-suite files (and HTTP request bodies)
   decode strictly: a misspelled key such as `targte:` or `guid:` is a named
   error with a suggestion, never silently ignored.
2. **Nothing clinical is guessed.** A local code that is not in an approved
   ConceptMap produces an error rather than an invented clinical meaning.
3. **Draft guides are labelled.** eClaims, KPS and eRx are published as drafts;
   validation reports include a warning so you do not mistake them for final.
4. **Strict mode is opt-in.** Normally you get a validation report next to your
   result. With `StrictValidation: true` (Go), `strict=True` (Python) or
   `serve --strict`, invalid resources produce an error instead.
5. **Production needs preparation.** The pinned HL7 dependency cache is required
   for production exchange, and production submission requires a DHA
   certification attestation. See [validation setup](docs/schema-validation.md)
   and [certification guidance](https://certification.dha.go.ke/regulatory-guide).
6. **The CLI serves on loopback by default.** External listeners require TLS
   and a bearer token. The configuration write flag also controls inline
   mappings sent through the Bundle API. When embedding the handlers, configure
   TLS and authentication on the parent server. See the [HTTP deployment guide](docs/api-and-cli.md#start-a-local-server).

---

## Documentation map (read in this order)

| Document | What you will learn |
|---|---|
| [Glossary](docs/glossary.md) | The few FHIR/DHA words used throughout the docs. |
| [Architecture](docs/architecture.md) | What the pieces are and how data flows through them. |
| [Declarative mapping guide](docs/mapping-guide.md) | Write and understand a mapping file, field by field. |
| [Schema & conformance validation](docs/schema-validation.md) | What validation checks, dependency setup, and how to read reports. |
| [CLI & HTTP REST API](docs/api-and-cli.md) | Every command and endpoint with copy-paste examples. |
| [Predefined routes & verification](docs/routes-and-testing.md) | Avoid hand-typed URLs and test your own database records. |
| [SDK guides](docs/sdks.md) | Complete Go, Python and TypeScript examples. |

Runnable examples live in [`examples/`](examples/) and the mapping format is
formally described in
[`examples/schemas/mapping-spec.schema.json`](examples/schemas/mapping-spec.schema.json).

---

## Development

```bash
go mod verify
go vet ./...
go test -race -p 1 ./...
go run golang.org/x/vuln/cmd/govulncheck@v1.8.0 ./...
npm --prefix sdk/typescript ci --ignore-scripts
npm --prefix sdk/typescript test
```

The minimum Go version is 1.26. The checkout selects Go 1.27.4 by default.
CI tests both Go versions, runs the Go suite on Linux, macOS and Windows, and
tests the installed Python wheel on Linux and Windows and the npm package on
Node.js 22 and 24. The pinned FHIR dependency cache uses roughly 601 MiB and
can be shared read-only by several processes.

```bash
python3 scripts/prepare_fhir_packages.py .dha-cache/hl7
export KENYA_FHIR_PACKAGE_CACHE="$PWD/.dha-cache/hl7"
```
