# CLI and HTTP REST API (step by step)

This guide assumes you have built the tool once:

```bash
go build -o bin/kenya-fhir ./cli
```

From the repository root you can also run commands with `go run ./cli …` while
developing. New words? See the [glossary](glossary.md).

---

## Part 1 — The command-line tool

### Your first two commands

```bash
# See the six guides the library knows about
./bin/kenya-fhir guides

# Turn a plain patient record into a FHIR Patient
./bin/kenya-fhir to-fhir \
  --guide core \
  --mappings ./examples/mappings \
  --mapping patient_mapping \
  --input ./examples/sample_patient.json
```

The second command prints JSON with two top-level keys:

```json
{
  "resource": { "resourceType": "Patient", "id": "P10023", "...": "..." },
  "validation": { "valid": true, "guide": "core", "issues": ["..."] }
}
```

`resource` is the transformed FHIR object. `validation` explains whether it
passed the guide's rules. If you mistype `--guide coree`, the command stops with
`did you mean "core"?` instead of silently using a different guide. The same
applies to subcommands (`validat`), flag names (`--gide`), and stray positional
arguments: usage errors exit with code 2 and a suggestion. `to-fhir` prints its
JSON result and then exits 2 when validation reports errors (with `--strict` it
stops with an error and exit code 1 instead), matching `validate`.

### All commands at a glance

| Command | Purpose | Common flags |
|---|---|---|
| `guides` | List the six guides, versions, statuses, dependencies and hashes | — |
| `profiles` | List profiles for a guide (or all guides) | `--guide core` |
| `routes` | List built-in and predefined routes, or validate your own route file | `--pack all`, `--routes-file f.yaml` |
| `to-fhir` | Application JSON → validated FHIR resource | `--guide`, `--mappings`, `--mapping`, `--input`, `--strict` |
| `from-fhir` | FHIR JSON → application fields | `--guide`, `--mappings`, `--mapping`, `--input`, `--strict` |
| `validate` | Check a FHIR resource or Bundle | `--guide`, `--profile`, `--version`, `--input` |
| `validate-stream` | Check one JSON request per stdin line (used by the Python SDK) | — |
| `structuremap` | Export a mapping as a FHIR `StructureMap` | `--mappings`, `--mapping` |
| `audit-package` | Inspect or download and verify an official guide package | `--guide`, `--online`, `--cache` |
| `verify` | Run real records through routes and check expected output | `--suite`, `--route`, `--data-file`, `--round-trip` |
| `serve` | Start the HTTP API and Studio UI | `--addr`, `--strict`, `--mappings`, `--routes`, `--warm-guides` |

### A conversion round trip

```bash
# 1. Transform and keep the FHIR output
./bin/kenya-fhir to-fhir --guide core --mappings ./examples/mappings \
  --mapping patient_mapping --input ./examples/sample_patient.json \
  > result.json

# 2. Extract just the resource (requires jq)
jq '.resource' result.json > patient.fhir.json

# 3. Validate it explicitly
./bin/kenya-fhir validate --guide core --profile kenya-core-patient \
  --input patient.fhir.json
# exit code: 0 valid, 2 invalid, 1 usage/IO error

# 4. Convert it back to application fields
./bin/kenya-fhir from-fhir --guide core --mappings ./examples/mappings \
  --mapping patient_mapping --input patient.fhir.json
```

### Start a local server

```bash
./bin/kenya-fhir serve \
  --addr 127.0.0.1:8080 \
  --mappings ./examples/mappings \
  --routes all \
  --warm-guides core \
  --strict
```

Open `http://localhost:8080/ui/` for the Studio UI, or keep using `curl` as
below. `--routes all` imports the ready-made domain paths described in
[routes and verification](routes-and-testing.md).

For a non-loopback listener, supply `--tls-cert` and `--tls-key` and set
`KENYA_FHIR_API_TOKEN`. Clients send `Authorization: Bearer <token>`. When using
the CLI behind a reverse proxy, configure the token on the CLI even if the two
processes communicate over loopback. An unauthenticated CLI listener requires
a loopback connection and a loopback `Host` such as `localhost` or `127.0.0.1`.
When embedding with `MountRoutes`, configure TLS, authentication and HTTP read,
write and idle timeouts on the host server.

`--allow-config-writes` enables mapping registration, route imports and inline
mappings in HTTP Bundle requests. For routine clinical traffic, load mappings
and custom routes at startup and keep this flag off. Use `--warm-guides` to load
the guides needed by your service before accepting traffic. On `SIGTERM` or
`Ctrl+C`, the CLI stops accepting connections and gives active requests up to
60 seconds to finish. The server admits up to eight concurrent requests by
default, based on the available CPU slots. Embedders can configure this with
`MountOptions.MaxConcurrentRequests`. The health endpoint remains available
when the request limit is reached.

---

## Part 2 — The HTTP API

All examples assume the server above is running on port 8080. Requests and
responses are JSON; response bodies carry `Cache-Control: no-store`.

### Check it is alive

```bash
curl -s http://localhost:8080/health
# {"status":"ok","service":"kenya-fhir"}
```

### Discover what is available

```bash
curl -s http://localhost:8080/v1/guides
curl -s "http://localhost:8080/v1/profiles?guide=eclaims"
curl -s http://localhost:8080/v1/routes
curl -s http://localhost:8080/v1/mappings
```

A mistyped guide (`?guide=coree`) returns HTTP 400 with a `did you mean "core"?`
message instead of an empty list.

### Transform a record

```bash
curl -s -X POST http://localhost:8080/v1/transform/to-fhir \
  -H 'Content-Type: application/json' \
  -d '{
    "mapping": "patient_mapping",
    "record": {
      "patient_id": "P10023",
      "sha_number": "SHA-900123",
      "full_name": "Jane Wanjiku",
      "birth_date": "1995-06-10",
      "gender": "female"
    }
  }'
```

The body is `{"resource": {...}, "validation": {...}}`. With `--strict`, an
invalid result returns HTTP 422 and an error message.

### Reverse-map a FHIR resource

```bash
curl -s -X POST http://localhost:8080/v1/transform/from-fhir \
  -H 'Content-Type: application/json' \
  -d '{"mapping":"patient_mapping","resource":{"resourceType":"Patient","id":"P10023","gender":"female"},"strict":false}'
# {"data": {"patient_id": "P10023", ...}}
```

### Validate a resource or Bundle

```bash
curl -s -X POST http://localhost:8080/v1/validate \
  -H 'Content-Type: application/json' \
  -d '{"guide":"core","profile":"kenya-core-patient","resource":{"resourceType":"Patient","id":"P1"}}'
```

Omit `guide` to use the adapter's configured guide (`serve --guide`, which
defaults to `core`). A validation response uses HTTP 200 and reports conformance
in its `valid` field.

### Compose a Bundle

```bash
curl -s -X POST http://localhost:8080/v1/bundle \
  -H 'Content-Type: application/json' \
  -d '{
    "type": "transaction",
    "use_uuids": true,
    "resolve_refs": true,
    "items": [
      {
        "MappingName": "patient_mapping",
        "Record": {"patient_id": "P10023", "sha_number": "SHA-900123", "full_name": "Jane Wanjiku", "birth_date": "1995-06-10", "gender": "female"},
        "Method": "POST"
      }
    ]
  }'
```

Use `Resource` for an existing FHIR object, or `MappingName` with `Record` for
a registered mapping. With `--allow-config-writes` (or
`MountOptions.AllowConfigurationWrites`), you can also pass `Mapping` as a
base64-encoded YAML or JSON mapping together with `Record`. Send exactly one of
`Resource`, `MappingName` or `Mapping` per item. Supported
Bundle types are `transaction`, `transaction-response`, `batch`, `batch-response`,
`document`, `message`, `collection`, `history` and `searchset`. The entry methods
are `POST` and `PUT`. Unsafe resource types and identifiers in Bundle entries
return HTTP 422.

### Register a mapping or import routes (needs `--allow-config-writes`)

```bash
curl -s -X POST http://localhost:8080/v1/mappings \
  -H 'Content-Type: application/json' \
  -d '{"spec":"name: custom_patient\nguide: core\nresource: Patient\nfields:\n  id:\n    target: id\n"}'

curl -s -X POST http://localhost:8080/v1/routes/import \
  -H 'Content-Type: application/json' \
  -d '{"pack":"all"}'
```

### Export a StructureMap and run verification

```bash
curl -s "http://localhost:8080/v1/structuremap?mapping=patient_mapping"
curl -s -X POST http://localhost:8080/v1/verify/run \
  -H 'Content-Type: application/json' \
  -d '{"cases":[{"route_id":"core.patient.to_fhir","records":[{"patient_id":"P1"}]}]}'
```

### Endpoint reference

| Method | Path | Body / query | Result |
|---|---|---|---|
| GET | `/health` | — | `{status: "ok"}` |
| GET | `/v1/guides` | — | All six guide descriptors |
| GET | `/v1/profiles` | `?guide=core` | Profiles (all guides when omitted) |
| GET | `/v1/mappings` | — | Registered mapping specs |
| POST | `/v1/mappings` | `{"spec": "YAML/JSON"}` | Register a mapping |
| GET | `/v1/routes` | — | Built-in and imported routes |
| POST | `/v1/routes/import` | `{"pack":"all"}`, `{"guides":[...]}` or `{"spec":"..."}` | Import routes |
| POST | `/v1/transform/to-fhir` | `{"mapping":..., "record":{...}}` | Resource + validation |
| POST | `/v1/transform/from-fhir` | `{"mapping":..., "resource":{...}, "strict":false}` | `{"data": {...}}` |
| POST | `/v1/validate` | `{"guide":..., "version":..., "profile":..., "resource":{...}}` | Validation report |
| POST | `/v1/bundle` | Bundle options and `items` | Bundle + validation |
| GET | `/v1/structuremap` | `?mapping=patient_mapping` | FHIR StructureMap |
| POST | `/v1/verify/run` | Verification suite | Verification report |
| GET | `/ui/` | — | Studio UI |

### Status codes and error shapes

| Code | Meaning |
|---|---|
| 200 / 201 | Success / resource created |
| 400 | Bad JSON or bad input (including mistyped guides and route packs) |
| 403 | Cross-origin request denied, or configuration and inline mapping permissions required |
| 404 | Unknown route. The JSON body includes `suggestion` when a similar path exists. |
| 405 | Wrong HTTP method; an `Allow` or `allowed_methods` field may be present |
| 413 | Request body exceeds 4 MiB |
| 422 | Transformation or validation failed |
| 503 | Server busy (`Retry-After: 1`) or adapter not configured |

Input errors generally include an `error` field. Request bodies accept a single
JSON object of at most 4 MiB. Numeric literals retain their precision when
decoded. Treat validation and verification reports as clinical data and keep
them out of routine request logs.
