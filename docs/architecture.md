# Architecture

`kenya-fhir` is organized as a **database-agnostic, framework-agnostic, bidirectional FHIR R4 transformation and validation engine** with optional connectors for databases and external HIE/SHA endpoints.

## Two Operating Modes

### Mode A — Pure Data Transformation (Zero Database Coupling)

Your application owns its PostgreSQL, MySQL, MongoDB, SQLite, Django, Go, or REST persistence layer and passes plain maps/dictionaries or JSON into the adapter:

```text
Application Record (JSON / map / dict)
  │
  ▼  mapping.Engine (declarative YAML/JSON or StructureMap)
FHIR R4 Resource / Bundle
  │
  ▼  validation.Validator (R4 engine and the selected DHA package)
ValidationResult (+ OperationOutcome)
  │
  ▼  mapping.Engine (FromFHIR)
Application Record (+ optional _unmapped_fhir)
```

No database drivers, credentials, or ORM models are required in Mode A.

### Mode B — Managed Integration

When onboarding relational or document stores directly, attach a `sources.Connector` and/or `exchange.Client` to `engine.Config`:

```text
SQL / NoSQL / CSV / JSON ──▶ sources.Connector (DiscoverSchema, FetchRecords, StreamRecords, TrackChanges)
                                    │
                                    ▼
                             engine.FHIRAdapter (ToFHIR, ComposeBundle, Validate)
                                    │
                                    ▼
                             exchange.Client (Stage gating, idempotency, rate limit, retries, PHI-redacted audit)
                                    │
                                    ▼
                             Kenya HIE / SHA / Hospital FHIR Endpoint
```

## Repository Package Map

| Package | Responsibility |
|---|---|
| [`profiles`](../profiles/registry.go) | Registry of all 6 Kenya DHA IGs, package aliases, SHA-256 package auditing (`PackageManager`), and upgrade diffing (`DiffProfiles`). |
| [`terminology`](../terminology/terminology.go) | ValueSet code checks, approved `ConceptMap` translations (`ErrUnmappedClinicalCode`), and official Kenya identifier system URIs. |
| [`mapping`](../mapping/engine.go) | Bidirectional YAML/JSON mapping parser, transforms, named slices, and HL7 FHIR R4 `StructureMap` export/import. |
| [`validation`](../validation/validator.go) | Local FHIR R4 validation against the published snapshots, FHIRPath invariants, slices, terminology bindings and Bundle rules. Includes `OperationOutcome` conversion. |
| [`sources`](../sources/connector.go) | Mode B `Connector` interface with `generic` (in-memory/CSV/JSON), `sql` (PostgreSQL, MySQL, SQLite, SQL Server, Oracle), and `nosql` (MongoDB/Redis/CouchDB abstraction). |
| [`exchange`](../exchange/client.go) | HIE/SHA HTTP client with `StageProduction` certification gating (`ErrCertificationRequired`), retries, rate limiting, and PHI-redacted audit records. |
| [`engine`](../engine/adapter.go) | Unified `FHIRAdapter` combining Mode A and Mode B workflows. |
| [`api`](../api/server.go) | HTTP REST server exposing transformation, validation, Bundle composition, profiles, and StructureMap export. |
| [`cli`](../cli/main.go) | `kenya-fhir` CLI tool and embedded Studio server. |
| [`sdk`](../sdk/) | Idiomatic Go facade (`sdk/go`), standalone/remote Python SDK (`sdk/python`), and TypeScript HTTP SDK (`sdk/typescript`). |

## Package Maturity & Upstream Auditing

Many DHA pages advertise `active` status while the underlying `package.json` sets `"notForPublication": true` and `"url": "file:///ig/output"`, or contains canonical URL mismatches across bundled `CodeSystem`/`ValueSet` files. `profiles.PackageManager` surfaces these conditions as structured `UpstreamIssue` records (`CI_BUILD_ARTIFACT`, `CANONICAL_URL_MISMATCH`, `PACKAGE_NAME_ALIAS_DRIFT`) without mutating official definitions.

## Certification Stage Gating

The high-level `FHIRAdapter.ExchangeBundle` validates the outgoing Bundle and requires the pinned dependency cache for production. `exchange.Client` provides the lower-level transport. A deploying organization obtains its certification and endpoint credentials from the receiving authority. `exchange.Client` enforces `ErrCertificationRequired` when `Stage == StageProduction` unless both `CertificationAttested == true` and a non-empty `CertificationID` are provided.

The exchange client uses HTTPS outside a loopback sandbox. Set `exchange.Config.Transport` for an endpoint that requires a private CA or mutual TLS. The client keeps the latest 256 audit entries by default. They contain the destination host, outcome, retry count and a resource-type summary. Use `ExchangeResponse.Audit` for operational logging. `ExchangeResponse.Body`, `RawBody` and row-level verification reports can contain clinical data and require the same access controls as the source records.
