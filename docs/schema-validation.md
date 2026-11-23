# Schema & Conformance Validation Guide

`kenya-fhir` provides four complementary layers of schema and conformance validation:

1. **FHIR R4 Resource & Bundle Validation** (`validation.Validator`)
2. **Mapping Specification Schema Validation** (`examples/schemas/mapping-spec.schema.json`)
3. **Mode B Source Database Schema Discovery** (`sources.Connector.DiscoverSchema`)
4. **DHA Package Auditing & Upgrade Impact Detection** (`profiles.PackageManager`, `profiles.DiffProfiles`)

---

## 1. FHIR R4 Resource & Bundle Validation

`validation.Validator` checks resources against the resolved Kenya DHA `ProfileDefinition`:

- **Profile & ResourceType checks**: Ensures `resourceType` matches the target profile and checks `meta.profile` presence (`META_PROFILE_MISSING` is an error when `meta.profile` has `min >= 1`, e.g. `kenya-core-patient`).
- **Parent-scoped cardinality**: Evaluates `min` and `max` per parent element instance (for example, each `Patient.name[]` item must have a non-empty `family` and `given`, without false errors when a patient has two names).
- **FHIR R4 primitive & complex types**: Validates real calendar `date` values (rejecting e.g. `2026-02-30`), `dateTime`, and `Reference` structure (`<Resource>/<id>`, `urn:uuid:...`, or URL).
- **Terminology ValueSet bindings**: Checks `required` bindings (error on invalid code) and `extensible` bindings (warning on invalid code) against `terminology.Registry`.
- **Patient identifier & FHIRPath checks**: Enforces non-empty `Patient.identifier[].value`, warns on missing `system`, and evaluates `pat-1` on `Patient.contact[]`.
- **Bundle rules**: Validates `Bundle.type` (`document`, `message`, `transaction`, `batch`, etc.), requires `Composition` first in `document` Bundles, `MessageHeader` first in `message` Bundles, `request.method`/`request.url` in `transaction`/`batch` entries, and checks intra-bundle `urn:uuid:` reference resolution.
- **Draft & CI Build notices**: Emits `DRAFT_IG_VERSION` (warning) for `0.1.0` draft guides (`eclaims`, `kps`, `erx`) and `CI_BUILD_NOTICE` (information) when `notForPublication=true`.

Convert any `ValidationResult` into a standard FHIR R4 `OperationOutcome`:

```go
valRes := adapter.Validate(resource, "kenya-core-patient")
outcome := validation.ToOperationOutcome(valRes)
```

Or via CLI:

```bash
./bin/kenya-fhir validate \
  --guide core \
  --profile kenya-core-patient \
  --input ./examples/data/valid_patient_fhir.json
```

Exit codes: `0` when valid, `2` when validation finds one or more errors, `1` on usage/IO error.

---

## 2. Mapping Specification Schema (`mapping-spec.schema.json`)

The JSON Schema at [`examples/schemas/mapping-spec.schema.json`](../examples/schemas/mapping-spec.schema.json) formally describes valid YAML/JSON mapping files (`name`, `guide`, `version`, `resource`, `profile`, `id_field`, `preserve_unmapped`, `defaults`, `fields`, `target`, `targets`, `transform`, `system`, `concept_map`, `reference_resource`, `default`, `required`).

The integration test `TestMappingSpecsConformToSchema` in [`tests/integration_test.go`](../tests/integration_test.go) verifies every YAML mapping in `examples/mappings/` against these schema rules and confirms each resolves to a registered Kenya DHA guide/profile.

---

## 3. Source Database Schema Discovery (Mode B)

Before authoring mappings for an existing PostgreSQL, MySQL, MongoDB, or CSV/JSON dataset, inspect its columns/fields using `DiscoverSchema`:

```go
schemas, err := connector.DiscoverSchema(ctx)
for _, tbl := range schemas {
    fmt.Println(tbl.Name, tbl.Columns)
}
```

- **SQL (`sources/sql`)**: Queries `information_schema.columns` filtered by `schemaName` (default `public` for PostgreSQL).
- **NoSQL (`sources/nosql`)**: Lists collections and samples documents to infer field names and Go types.
- **Generic (`sources/generic`)**: Inspects loaded JSON/CSV collections.

---

## 4. Official DHA Package Auditing & Upgrade Diffing

Verify official `package.tgz` checksums and detect upstream canonical mismatches without altering official definitions:

```bash
./bin/kenya-fhir audit-package --guide core --online --cache .dha-cache
./bin/kenya-fhir audit-package --guide erx --online --cache .dha-cache
```

Detect breaking schema changes when upgrading a DHA guide version:

```go
changes := profiles.DiffProfiles(oldProfile, newProfile)
impacts := adapter.CheckGuideUpgrade(newProfile)
```

`DiffProfiles` flags `ADDED_MANDATORY`, `CARDINALITY_TIGHTENED`, `BINDING_CHANGED` (`Breaking: true`), and `REMOVED_ELEMENT`.
