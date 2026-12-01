# SDK guides: Go, Python and TypeScript

This page contains complete, small programs you can copy and adapt. If a word is
unfamiliar, check the [glossary](glossary.md). If you want a quick CLI version
first, start with the [README](../README.md).

---

## Choose your entry point

| You are... | Use | Notes |
|---|---|---|
| Writing Go, want a quick transformation | **root package** `kenyafhir.Transform` | No adapter, no server, no setup. |
| Writing a long-running Go service | **`kenyafhir.NewAdapter`** | Reuse one adapter; it caches guides and mappings. |
| Writing Python, want local transformation | **`FHIRAdapter` without `engine_url`** | Needs the `kenya-fhir` CLI binary for validation. |
| Writing Python, have a running server | **`FHIRAdapter(engine_url=...)`** | All work happens in the Go service. |
| Writing JavaScript/TypeScript | **`KenyaFHIRClient`** | HTTP client for a running server; uses `fetch`. |
| Just exploring | **CLI** | See [CLI & HTTP API](api-and-cli.md). |

Everything works without a database unless you deliberately attach a Mode B
`Connector`.

---

## Go: one-shot helpers (root package)

Use Go 1.26 or newer and configure Git credentials for the private repository.
Run the following inside your application's Go module, replacing `COMMIT_SHA`
with the tested commit or release tag to pin. Go records an untagged commit as a
pseudo-version. [Go module version queries](https://go.dev/ref/mod#version-queries)

```bash
export GOPRIVATE="${GOPRIVATE:+$GOPRIVATE,}github.com/mwangigitau/kenya-fhir"
go get github.com/mwangigitau/kenya-fhir@COMMIT_SHA
```

For an existing local checkout, set a module replacement inside your application.

```bash
go mod edit -require=github.com/mwangigitau/kenya-fhir@v0.0.0
go mod edit -replace=github.com/mwangigitau/kenya-fhir=/path/to/kenya-fhir
```

If you used the original `github.com/kenya-fhir/kenya-fhir` path with a local
replacement, update your imports and `go.mod` to the repository path above.

```go
package main

import (
    "fmt"
    "log"

    kenyafhir "github.com/mwangigitau/kenya-fhir"
)

const mapping = `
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
  gender:
    target: gender
    concept_map: kenya-gender
`

func main() {
    record := map[string]any{
        "patient_id": "P10023",
        "full_name":  "Jane Wanjiku",
        "gender":     "F",
    }

    result, err := kenyafhir.Transform([]byte(mapping), record)
    if err != nil {
        log.Fatal(err) // includes "did you mean" hints for typos
    }
    fmt.Println(string(result.JSON))

    // Check the result explicitly (strict mode would also return an error).
    report, err := kenyafhir.ValidateJSON(result.JSON, kenyafhir.WithGuide(kenyafhir.GuideCore))
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println("valid:", report.Valid, "issues:", len(report.Issues))

    // Go back to application fields.
    appData, err := kenyafhir.FromFHIR([]byte(mapping), result.Resource)
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println("full_name:", appData["full_name"])
}
```

Other one-shot helpers include `TransformJSON` (JSON bytes in), `TransformFile`
(mapping read from disk), `Validate`, `ComposeBundle`, `ParseMapping`,
`LoadMappingsDir` and `ToOperationOutcome`.

When passing JSON bytes or a JSON string to the Go SDK, dynamically typed
numbers use `json.Number`. Use `String`, `Int64` or `Float64` according to the
target field. Values in a caller-built Go map keep their Go types during
identity mappings.

Options you can pass to these calls:

| Option | Purpose |
|---|---|
| `WithGuide(kenyafhir.GuideEClaims)` | Choose a guide (default: `core`). |
| `WithVersion("1.0.0")` | Pin an exact guide version. |
| `WithStrictValidation(true)` | Return an error on conformance errors. |
| `WithPackageCache("/path/to/hl7")` | Use pinned dependencies instead of embedded ones. |

Parsed mappings and adapters are cached internally (with size limits and
concurrency-safe construction), so repeated calls do not reparse the same YAML.

---

## Go: stateful adapter (services)

```go
package main

import (
    "log"

    kenyafhir "github.com/mwangigitau/kenya-fhir"
)

func main() {
    adapter, err := kenyafhir.NewAdapter(kenyafhir.Config{
        Guide:            kenyafhir.GuideCore,
        Version:          "1.0.0",
        MappingsDir:      "./examples/mappings",
        StrictValidation: true,
    })
    if err != nil {
        log.Fatal(err)
    }
    // Create once at startup; reuse for every request and every goroutine.
    result, err := adapter.ToFHIR("patient_mapping", map[string]any{
        "patient_id": "P10023",
        "sha_number": "SHA-900123",
        "full_name":  "Jane Wanjiku",
        "birth_date": "1995-06-10",
        "gender":     "female",
    })
    if err != nil {
        log.Fatal(err)
    }
    log.Printf("produced %s", result.Resource["resourceType"])

    if _, err := adapter.FromFHIR("patient_mapping", result.Resource); err != nil {
        log.Fatal(err)
    }
}
```

The `sdk/go` facade (`github.com/mwangigitau/kenya-fhir/sdk/go`) exposes the same
adapter plus `WithSource`, `NewExchangeClient`, `MountRoutes`,
`PredefinedRoutePack`, `LoadRoutePackFile` and `NewVerifier` for older
integrations. The root package re-exports these too.

Mode B add-ons, if you need them (only after reading
[architecture](architecture.md)):

```go
// connector is a sources.Connector from sources/sql, sources/nosql or sources/generic.
cfg := kenyafhir.WithSource(kenyafhir.Config{Guide: kenyafhir.GuideCore}, connector)
client := kenyafhir.NewExchangeClient(kenyafhir.ExchangeConfig{
    BaseURL: "https://hie.example.go.ke/fhir",
    Stage:   kenyafhir.StageSandbox,
})
cfg.ExchangeClient = client
```

For SQL, use `sql.OpenContext` with a startup deadline, or wrap your existing
connection pool with `sql.NewFromStdDB`. `database/sql` streaming uses one
cursor and applies the row limit in SQL. With a custom `QueryExecutor`, the
stream limit determines the page size. Close a connector when your application
owns its lifetime and has finished using it.

Use `Adapter.ExchangeBundleWithOptions` to validate and submit a Bundle with
a key persisted by your application. Store the original Bundle alongside an
opaque, randomly generated key so a restarted job can replay the same request.

```go
response, err := adapter.ExchangeBundleWithOptions(ctx, bundle, kenyafhir.SubmissionOptions{
    IdempotencyKey: operationKey,
})
```

Keys can contain up to 128 ASCII letters, digits, dots, dashes or underscores.
The transport sends the key in `X-Idempotency-Key` and the receiving endpoint
must enforce deduplication. Set `DisableRetries: true` for endpoints without
that guarantee. By default the SDK generates a fresh key per call and reuses it
for transport retries. Audit records include SDK-generated keys, and responses
can contain clinical data. Use a deadline on `ctx` for the whole submission.
The client timeout applies to each HTTP attempt.

Automatic backoff is capped at 30 seconds. The client honours `Retry-After`
on retryable responses and returns the last HTTP status to the caller when the
requested wait exceeds 30 seconds. [HTTP Retry-After](https://www.rfc-editor.org/rfc/rfc9110.html#name-retry-after)

Runnable Go programs:
[`examples/go/mode_a_transform`](../examples/go/mode_a_transform/main.go),
[`examples/go/schema_validation`](../examples/go/schema_validation/main.go),
[`examples/go/mode_b_managed`](../examples/go/mode_b_managed/main.go),
[`examples/go/routes_and_db_verify`](../examples/go/routes_and_db_verify/main.go).

---

## Python SDK

### Setup

Install with Python 3.9 or newer. Run these commands from the checkout root.

```bash
python -m pip install './sdk/python[yaml]'

# Build the CLI that standalone mode uses for local validation.
go build -o bin/kenya-fhir ./cli
export KENYA_FHIR_CLI="$PWD/bin/kenya-fhir"
```

For a wheel, run `python -m pip wheel --no-deps --wheel-dir sdk/python/dist ./sdk/python`
and install the resulting `kenya_fhir-*.whl` in the application environment. The `yaml` extra
installs PyYAML for full YAML support. The SDK can also read JSON mappings and
the simple YAML used in the examples with its built-in parser. On Windows,
build `bin/kenya-fhir.exe` and set `KENYA_FHIR_CLI` to that file. The subprocess
inherits `KENYA_FHIR_PACKAGE_CACHE` for pinned dependencies.

### Standalone (no server)

```python
from kenya_fhir import FHIRAdapter

adapter = FHIRAdapter(
    guide="core",
    version="1.0.0",
    mappings="./examples/mappings",
    strict=True,
)

patient = {
    "patient_id": "P10023",
    "sha_number": "SHA-900123",
    "full_name": "Jane Wanjiku",
    "birth_date": "1995-06-10",
    "gender": "F",
}
try:
    fhir_patient = adapter.to_fhir("patient_mapping", patient)
    report = adapter.validate(fhir_patient, profile="kenya-core-patient")
    print("valid:", report.valid, report.errors)

    app_data = adapter.from_fhir("patient_mapping", fhir_patient)
    print("round-tripped:", app_data["full_name"])

    result = adapter.call_route("core.patient.to_fhir", patient)
    print(result["validation"]["valid"])
finally:
    adapter.close()  # stops the validator subprocess
```

`validate(...)` returns a `ValidationResult` with `valid`, `guide`, `version`,
`status`, `errors`, `warnings` and `dependency_mode`. A missing mappings
directory, a mistyped guide or a mistyped mapping name raises an error with a
suggestion.

The standalone adapter keeps its CLI validator warm across calls. A local
validation request has a 75-second response timeout by default. Set
`validation_timeout` in seconds to adjust it. On timeout the adapter raises
`TimeoutError`, reaps the subprocess and starts a new one on the next call.

### Remote engine mode

```python
remote = FHIRAdapter(
    guide="core",
    engine_url="http://localhost:8080",   # HTTPS outside loopback
    api_token="my-secret",                 # optional bearer token
)
result = remote.to_fhir("patient_mapping", patient)
remote.close()
```

In this mode mapping and validation happen in the Go server; the Python SDK is
a thin client. Redirects are refused. Requests are capped at 4 MiB and responses
at 8 MiB.

See [`examples/python/quickstart.py`](../examples/python/quickstart.py).

---

## TypeScript / JavaScript SDK

From the checkout root, build and pack the SDK with Node.js 22.18 or newer.

```bash
cd sdk/typescript
npm ci --ignore-scripts
npm pack
```

In your application, run `npm install /path/to/kenya-fhir-sdk-0.1.0.tgz`.
The tarball provides an ES module and TypeScript declarations. Start the API
server with your mappings before running the client. See the [CLI guide](api-and-cli.md#start-a-local-server).

```ts
import { KenyaFHIRClient, PREDEFINED_ROUTES } from '@kenya-fhir/sdk';

const client = new KenyaFHIRClient('http://localhost:8080', 'my-secret'); // token optional

const guides = await client.listGuides();
const profiles = await client.listProfiles('core');

const result = await client.toFHIR('patient_mapping', {
  patient_id: 'P10023',
  sha_number: 'SHA-900123',
  full_name: 'Jane Wanjiku',
  birth_date: '1995-06-10',
  gender: 'female',
});
console.log(result.resource, result.validation.valid);

const back = await client.fromFHIR('patient_mapping', result.resource);
const report = await client.validate('core', result.resource, 'kenya-core-patient');

// Use a predefined route ID instead of typing a URL
const viaRoute = await client.callRoute('core.patient.to_fhir', {
  patient_id: 'P10023',
});
console.log(PREDEFINED_ROUTES['core.patient.to_fhir']);
```

Other methods: `listMappings`, `registerMapping`, `listRoutes`, `importRoutes`,
`composeBundle`, `exportStructureMap`, `runVerification`.

The client checks guide IDs, route packs and known route IDs locally. It
requires HTTPS outside loopback, refuses redirects, and limits requests to
4 MiB and responses to 8 MiB. Use strings for identifiers. For FHIR decimals
beyond the precision of a JavaScript `number`, pass the original JSON to the
Go SDK or CLI.

See [`examples/typescript/quickstart.ts`](../examples/typescript/quickstart.ts).

---

## Common beginner pitfalls

| Pitfall | What to do instead |
|---|---|
| Creating a new Go adapter per request | Create one at startup and reuse it. Guide compilation is expensive. |
| Expecting errors to be warnings | By default you get a report. Enable strict mode if invalid data must fail. |
| Using a guide alias in a flag | Aliases work (`fhir.kenyaClaimsIG` → `eclaims`), but the short ID is clearer. |
| Misspelling a name | Read the `did you mean` message; all SDKs provide one. |
| Using `http://` for a remote engine/server | Use HTTPS outside loopback. |
| Forgetting `adapter.close()` in Python | Always close in a `finally` block to stop the validator subprocess. |
| Sending patient data through `verify` logs | Treat `ExchangeResponse.RawBody`, `Body` and verification reports as clinical data. Audit entries are redacted; those reports are not. |
| Submitting to production without certification | Provide `CertificationAttested` and `CertificationID`; otherwise `ErrCertificationRequired` is returned. |
| Running a Python local adapter without the CLI binary | Build `bin/kenya-fhir` and set `KENYA_FHIR_CLI`. |

---

## Where to go next

- [Mapping guide](mapping-guide.md) — write mappings for your own fields.
- [Validation guide](schema-validation.md) — understand reports and dependency setup.
- [Routes and verification](routes-and-testing.md) — serve and test real records.
- [API and CLI reference](api-and-cli.md) — every flag and endpoint.
