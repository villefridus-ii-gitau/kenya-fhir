# Architecture: how the library fits together

If you only remember one thing, remember this: **the library is a translator
and a checker, not a database.** Your application owns the data; the library
changes its shape into FHIR and checks the result.

New words? See the [glossary](glossary.md).

---

## The two modes

### Mode A — transform only (start here)

In Mode A you pass a plain Go map, JSON bytes, or a Python dictionary into the
library and get a FHIR resource back. Nothing is read from a database and
nothing is sent over the network.

```text
  your application record
  {"patient_id": "P10023", ...}
             │
             │  a mapping says which field goes where
             ▼
       mapping engine
             │
             ▼
  FHIR Patient resource
  {"resourceType": "Patient", "id": "P10023", ...}
             │
             │  a validator checks the guide's rules
             ▼
  validation report
  {valid: true, issues: [...]}
             │
             │  optionally reverse the mapping
             ▼
  application fields again (FromFHIR)
```

Typical users: a Go/Python service that already reads its own database, a
command-line import script, a test that checks a fixture.

### Mode B — managed integration (optional)

In Mode B the library can also fetch records and submit the result.

```text
 SQL / NoSQL / CSV / JSON
          │
          │  sources.Connector: discover tables, page through rows,
          │  stream records, track changes
          ▼
   FHIRAdapter (transform + validate + bundle)
          │
          │  exchange.Client: stage gate, retry, rate limit,
          │  idempotency key, PHI-redacted audit entry
          ▼
   Kenya HIE / SHA / hospital FHIR endpoint
```

Mode B is opt-in: you attach a connector with `WithSource` or `Config.SourceConnector`
and an `exchange.Client` when you need them. Mode A users never see these parts.

---

## Which package do I actually need?

| If you want to... | Use | Do not need |
|---|---|---|
| Transform one record in a script | root package `kenyafhir.Transform` | adapters, connectors, server |
| Build a long-running service | `kenyafhir.NewAdapter` or `sdk/go` | connectors unless you use Mode B |
| Write or debug a mapping | `mapping` package and [`mapping-guide.md`](mapping-guide.md) | FHIR internals |
| Understand a validation report | `validation` package and [`schema-validation.md`](schema-validation.md) | network access |
| Pick a guide or profile | `profiles` registry | package downloads |
| Translate local codes | `terminology` ConceptMaps | external terminology servers |
| Read from SQL/NoSQL/CSV | `sources` connectors | Mode A helpers |
| Send bundles to HIE/SHA | `exchange` client | nothing else for transport |
| Serve HTTP routes | `api` server or `MountRoutes` | writing route strings yourself |
| Test real records against routes | `verify` runner | a running server (it can run in-process) |
| Use Python or JavaScript | [`sdk/python`](../sdk/python/) or [`sdk/typescript`](../sdk/typescript/) | Go knowledge |

---

## Package map (for the curious)

| Package | What it does |
|---|---|
| [`profiles`](../profiles/registry.go) | Knows the six DHA guides, their aliases, versions, profiles and package metadata. Also audits official archives (`PackageManager`) and diffs guide versions. |
| [`terminology`](../terminology/terminology.go) | ValueSet code checks, approved ConceptMap translations, and the official Kenya identifier system URLs. |
| [`mapping`](../mapping/engine.go) | Parses YAML/JSON mappings, applies transforms, handles named slices, and exports/imports FHIR `StructureMap` resources. |
| [`validation`](../validation/validator.go) | Runs the local FHIR R4 validator with the selected guide and converts results to `OperationOutcome`. |
| [`sources`](../sources/connector.go) | The Mode B `Connector` interface plus `generic` (memory/CSV/JSON), `sql` and `nosql` implementations. |
| [`exchange`](../exchange/client.go) | The stage-gated HTTP transport with retries, idempotency, rate limiting and privacy-safe audit records. |
| [`engine`](../engine/adapter.go) | The `FHIRAdapter` that ties Mode A and Mode B together. |
| [`api`](../api/server.go) | HTTP/JSON server and predefined route dispatch. |
| [`cli`](../cli/main.go) | The `kenya-fhir` command-line tool and Studio server. |
| [`sdk`](../sdk/) | Go facade, Python SDK and TypeScript SDK. |

---

## Two design rules worth understanding

### 1. Validation is local and guide-specific

Each guide is loaded into its own validation context. Publishers sometimes reuse
the same terminology URL with different contents, so mixing guides in one
context would give wrong answers. Validation never downloads definitions and
never sends your resource anywhere. See [validation](schema-validation.md).

### 2. Bad input should be obvious, not mysterious

Public functions are defensive:

- Mistyped identifiers produce `did you mean` suggestions (guides, profiles,
  route packs, mappings, transforms, ConceptMaps, stages, route IDs).
- Nil and zero-value objects return errors instead of panicking.
- Typed-nil database connectors are detected before they are used.
- Invalid Bundle options, exchange settings and HTTP prefixes are rejected
  early, with an explanation.

That matters in a shared library, because a typo in configuration should not
silently change what is validated or crash a service at 2 a.m.

---

## Guide maturity and certification (read before production)

Several guide pages say `active` while their package manifest says
`notForPublication` or has a mismatched canonical URL. The library reports those
facts as `Issues` and `UpstreamIssue` records rather than quietly editing the
official definitions.

Production submission is deliberately gated:

- `exchange.Client` refuses `StageProduction` unless
  `CertificationAttested == true` **and** `CertificationID` is non-empty
  (`ErrCertificationRequired`).
- `FHIRAdapter.ExchangeBundle` and `ExchangeBundleWithOptions` validate the
  payload before submission and require the pinned dependency cache in
  production. Use `exchange.Client` directly for payloads your application has
  already validated.
- HTTPS is required outside a loopback sandbox. Set `exchange.Config.Transport`
  for a private CA or mutual TLS.

Audit entries contain the destination host, outcome, attempt count,
SDK-generated request keys and a resource-type summary. Keep
`ExchangeResponse.Body`, `RawBody` and verification reports under the same
access controls as patient records. Use a persisted submission key and the
original Bundle when your application schedules a replay. [SDK exchange setup](sdks.md#go-stateful-adapter-services)
