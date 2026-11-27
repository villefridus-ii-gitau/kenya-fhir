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
`did you mean "core"?` instead of silently using a different guide.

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

**Exposing it beyond your own machine:** supply `--tls-cert`, `--tls-key` and set
`KENYA_FHIR_API_TOKEN`. The CLI refuses a non-loopback listener without both.
Clients then send `Authorization: Bearer <token>`. Remote configuration changes
(`POST /v1/mappings`, `POST /v1/routes/import`) additionally require
`--allow-config-writes`.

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

Use exactly one of `Resource` (a ready FHIR object), `MappingName` (a mapping you
already registered), or `Mapping` (inline YAML/JSON with `Record`). Supported
Bundle types are `transaction`, `transaction-response`, `batch`, `batch-response`,
`document`, `message`, `collection`, `history` and `searchset`; entry methods are
`POST` and `PUT`. Mistyped values return HTTP 422 with a suggestion.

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
| 403 | Cross-origin request denied, or configuration writes disabled |
| 404 | Unknown route. The JSON body includes `suggestion` when a similar path exists. |
| 405 | Wrong HTTP method; an `Allow` or `allowed_methods` field may be present |
| 413 | Request body exceeds 4 MiB |
| 422 | Transformation or validation failed |
| 503 | Server busy (`Retry-After: 1`) or adapter not configured |

Errors are JSON: `{"error": "..."}`. Request bodies are limited to one JSON
value of at most 4 MiB, responses to patient data carry no caching, and unknown
paths try to help you fix the typo.
