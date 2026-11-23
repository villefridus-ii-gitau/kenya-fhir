# CLI & HTTP REST API Reference

## CLI (`kenya-fhir`)

Build the binary:

```bash
go build -o bin/kenya-fhir ./cli
```

### Subcommands

| Command | Purpose |
|---|---|
| `kenya-fhir guides` | Print metadata, versions, statuses, dependencies, and SHA-256 hashes for all 6 DHA IGs. |
| `kenya-fhir profiles --guide <id>` | List profiles registered for `core`, `eclaims`, `kps`, `erx`, `ems`, or `nccp` (or `""` for all). |
| `kenya-fhir routes [--pack all\|core\|...] [--routes-file <file>]` | List built-in and predefined DHA routes or validate a custom YAML/JSON route pack. |
| `kenya-fhir verify [--suite <file> \| --route <id>] [--db-dialect ...] [--db-dsn ...]` | Connect to SQLite/PostgreSQL/MySQL or CSV/JSON, execute HTTP API routes, and verify outputs against expectations. |
| `kenya-fhir audit-package --guide <id> [--online] [--cache .dha-cache]` | Audit offline embedded metadata or download, SHA-256 verify, and audit a live `package.tgz` from `fhir.dha.go.ke`. |
| `kenya-fhir to-fhir --guide <id> --mappings <dir> --mapping <name> --input <file.json>` | Transform a JSON application record into a validated FHIR R4 resource. |
| `kenya-fhir from-fhir --guide <id> --mappings <dir> --mapping <name> --input <fhir.json>` | Reverse-map a FHIR R4 JSON resource back to application fields. |
| `kenya-fhir validate --guide <id> [--version v] [--profile p] --input <fhir.json>` | Validate a FHIR resource or Bundle (exits `0` if valid, `2` if invalid). |
| `kenya-fhir structuremap --mappings <dir> --mapping <name>` | Export a mapping spec as an HL7 FHIR R4 `StructureMap` JSON resource. |
| `kenya-fhir serve [--addr :8080] [--mappings ./examples/mappings] [--guide core]` | Start the HTTP REST API and Studio UI. |

---

## HTTP REST API

Start the server:

```bash
./bin/kenya-fhir serve --addr :8080 --mappings ./examples/mappings
```

Open `http://localhost:8080/ui/` in a browser for the Studio UI, or call the JSON endpoints below:

### `GET /health`
```bash
curl -s http://localhost:8080/health
```

### `GET /v1/guides` and `GET /v1/profiles?guide=core`
```bash
curl -s http://localhost:8080/v1/guides
curl -s "http://localhost:8080/v1/profiles?guide=eclaims"
```

### `GET /v1/mappings` and `POST /v1/mappings`
```bash
curl -s http://localhost:8080/v1/mappings

curl -s -X POST http://localhost:8080/v1/mappings \
  -H 'Content-Type: application/json' \
  -d '{"spec":"name: custom_patient\nguide: core\nresource: Patient\nfields:\n  id:\n    target: id\n"}'
```

### `POST /v1/transform/to-fhir`
```bash
curl -s -X POST http://localhost:8080/v1/transform/to-fhir \
  -H 'Content-Type: application/json' \
  -d '{
    "mapping": "patient_mapping",
    "record": {
      "patient_id": "P10023",
      "full_name": "Jane Wanjiku",
      "birth_date": "1995-06-10",
      "gender": "female"
    }
  }'
```

### `POST /v1/transform/from-fhir`
```bash
curl -s -X POST http://localhost:8080/v1/transform/from-fhir \
  -H 'Content-Type: application/json' \
  -d '{"mapping":"patient_mapping","resource":{"resourceType":"Patient","id":"P10023","gender":"female"}}'
```

### `POST /v1/validate`
```bash
curl -s -X POST http://localhost:8080/v1/validate \
  -H 'Content-Type: application/json' \
  -d @<(jq -n --slurpfile r examples/data/valid_patient_fhir.json '{guide:"core",profile:"kenya-core-patient",resource:$r[0]}')
```

### `POST /v1/bundle`
```bash
curl -s -X POST http://localhost:8080/v1/bundle \
  -H 'Content-Type: application/json' \
  -d '{
    "type": "transaction",
    "use_uuids": true,
    "resolve_refs": true,
    "items": [
      {"MappingName":"patient_mapping","Record":{"patient_id":"P10023","full_name":"Jane Wanjiku","birth_date":"1995-06-10","gender":"female"}}
    ]
  }'
```

### `GET /v1/structuremap?mapping=patient_mapping`
```bash
curl -s "http://localhost:8080/v1/structuremap?mapping=patient_mapping"
```
