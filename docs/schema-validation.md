# Schema and conformance validation (understanding the report)

**Validation** means checking a FHIR resource against the rules published for a
Kenya DHA guide: which fields must exist, how many times they may appear, which
codes are allowed, and how references inside Bundles must resolve.

If this is a new topic, read the [glossary](glossary.md) first.

---

## 1. What actually gets checked

The library uses the official FHIR R4 4.0.1 definitions together with the
selected guide's package. It checks:

- the basic FHIR resource structure (`resourceType`, required fields);
- profile rules: cardinality, fixed values, slices and extensions;
- FHIRPath invariants (cross-field rules the guide declares);
- terminology bindings using bundled ValueSets and your approved ConceptMaps;
- Bundle entry structure, declared entry profiles and `urn:uuid:` references
  to other entries in the same Bundle. If no entry declaration selects a
  profile from the requested guide for that resource type, validation applies
  the guide's default profile where one exists. For an ambiguous resource type,
  supply a profile from the guide in the entry's `meta.profile`.

Validation is **local**: no definitions are downloaded at runtime and no patient
data is transmitted. Each guide has its own context because publishers reuse
some terminology URLs with different contents.

The validator accepts up to 64 nested JSON objects and arrays. It reports
`NESTING_TOO_DEEP` when a FHIR resource exceeds this depth.

### A minimal example

```go
result, err := kenyafhir.ValidateJSON(fhirJSON, kenyafhir.WithGuide(kenyafhir.GuideCore))
if err != nil {
    return err
}
if !result.Valid {
    for _, issue := range result.Issues {
        fmt.Printf("%s %s: %s\n", issue.Severity, issue.Code, issue.Message)
    }
}
```

Or from the command line:

```bash
./bin/kenya-fhir validate \
  --guide core \
  --profile kenya-core-patient \
  --input ./examples/data/valid_patient_fhir.json
# exit code 0 = valid, 2 = validation errors, 1 = usage/IO error
```

---

## 2. How to read a `ValidationResult`

```json
{
  "valid": true,
  "guide": "core",
  "guide_version": "1.0.0",
  "guide_status": "active",
  "build_maturity": "ci-local-build",
  "dependency_mode": "embedded-r4",
  "profile_url": "https://fhir.dha.go.ke/core/StructureDefinition/kenya-core-patient",
  "issues": [
    { "severity": "information", "code": "CI_BUILD_NOTICE", "message": "..." }
  ]
}
```

| Field | Meaning |
|---|---|
| `valid` | `false` only when at least one **error**-level issue exists. Warnings do not make a resource invalid. |
| `guide`, `guide_version` | Which guide and version were actually used. |
| `guide_status` | `active` or `draft`. Draft guides also add a warning issue. |
| `build_maturity` | `ci-local-build` means the published archive is a build artifact; expect the `CI_BUILD_NOTICE`. |
| `dependency_mode` | `embedded-r4` or `pinned-cache` (see below). |
| `profile_url` | The canonical URL of the profile used. |
| `issues` | The detailed findings, each with `severity`, `code`, optional `path` and a message. |

Common issue codes:

| Code | Meaning / what to do |
|---|---|
| `REQUIRED_FIELD_MISSING` | A mandatory element is absent or empty. Add it to your mapping or input data. |
| `INVALID_DATE_FORMAT` | A date such as `birthDate` is not a valid FHIR date. Check your `date` transform. |
| `TERMINOLOGY_BINDING_ERROR` | A code is not in the required ValueSet. Use an approved ConceptMap entry. |
| `PROFILE_RESOLUTION_ERROR` | The guide/profile could not be found. The message includes a `did you mean` hint for typos. |
| `RESOURCE_TYPE_MISMATCH` | You selected a profile for a different resource type. |
| `UNRESOLVED_BUNDLE_REFERENCE` | A `urn:uuid:` reference has no matching Bundle entry. |
| `PACKAGE_UNAVAILABLE` | The pinned cache is missing files, or the selected guide has no package. |

Convert any report to a standard FHIR `OperationOutcome`:

```go
outcome := kenyafhir.ToOperationOutcome(result)
```

---

## 3. Embedded definitions vs the pinned cache

There are two dependency modes:

| Mode | When it is used | What it means |
|---|---|---|
| `embedded-r4` | Default | The selected DHA guide plus FHIR R4 definitions embedded in the engine. Good for development and tests. |
| `pinned-cache` | You set `KENYA_FHIR_PACKAGE_CACHE` or `Config.PackageCache` | The selected guide plus its SHA-256-verified HL7/DICOM dependencies. Required for production exchange. |

Prepare the cache once on a trusted build or deployment host:

```bash
python3 scripts/prepare_fhir_packages.py .dha-cache/hl7
export KENYA_FHIR_PACKAGE_CACHE="$PWD/.dha-cache/hl7"
```

For an offline host, pass `--archives DIR` with the locked `name#version.tgz`
files. Mount the resulting directory read-only in your application. The lock
file is [`profiles/dependency-lock.json`](../profiles/dependency-lock.json); the
installer verifies every SHA-256 digest before extraction.

In Go you can override the environment variable per adapter:

```go
adapter, err := kenyafhir.NewAdapter(kenyafhir.Config{
    Guide:        kenyafhir.GuideCore,
    PackageCache: "/opt/kenya-fhir/hl7",
})
```

Dependencies load on first use of a guide. To avoid that work in the first
request, warm the guides at startup:

```go
err := adapter.Validator().PrepareGuide(ctx, kenyafhir.GuideCore, "")
```

```bash
./bin/kenya-fhir serve --warm-guides core,eclaims --strict
```

Check the six guides' publisher examples against the prepared cache when
upgrading the SDK or its dependencies.

```bash
python3 scripts/check_fhir_examples.py --cli ./bin/kenya-fhir
```

---

## 4. Strict mode: report or error?

By default, transformation returns a result *and* a validation report. You
decide what to do with errors.

With strict mode, errors become returned errors:

| Language | How to enable |
|---|---|
| Go one-shot | `kenyafhir.Transform(mapping, record, kenyafhir.WithStrictValidation(true))` |
| Go adapter | `kenyafhir.Config{StrictValidation: true}` |
| Python | `FHIRAdapter(..., strict=True)` |
| HTTP CLI | `serve --strict` |
| Imported route | Set `strict: true` on the route spec |

`FromFHIR` can validate before reverse mapping: pass `strict=true` in the HTTP
body, set the adapter option, or call `FromFHIRContext` with `strict=true`.

---

## 5. The four validation layers

This library has four kinds of checking. Beginners usually need only the first
two.

### Layer 1 — FHIR resources and Bundles

What this document covers above. Use `Validate`, `ValidateJSON`,
`ValidateResource`, `ValidateBundle` or the HTTP `/v1/validate` endpoint.

### Layer 2 — Mapping specification schema

Mapping files can be checked against
[`examples/schemas/mapping-spec.schema.json`](../examples/schemas/mapping-spec.schema.json).
The test `TestMappingSpecsConformToSchema` in
[`tests/integration_test.go`](../tests/integration_test.go) checks every bundled
mapping. At runtime, `ParseMapping` also verifies paths, allowed transforms,
required `name`, and that `resource` or `profile` is present.

### Layer 3 — Source database schema discovery (Mode B)

Before writing a mapping for an existing database, look at the real columns:

```go
schemas, err := connector.DiscoverSchema(ctx)
for _, table := range schemas {
    fmt.Println(table.Name, table.Columns)
}
```

The SQL connector reads the database catalog (scope: `public` for PostgreSQL by
default; current database/schema for MySQL, SQL Server and Oracle; SQLite catalog
for SQLite). The NoSQL connector samples documents; the generic connector
inspects loaded CSV/JSON collections. The `verify` runner uses this to warn you
when your mapping expects a column that does not exist.

### Layer 4 — Official package auditing and upgrade impact

`PackageManager` verifies SHA-256 checksums and reports upstream anomalies
without modifying official resources:

```bash
./bin/kenya-fhir audit-package --guide core
./bin/kenya-fhir audit-package --guide erx --online --cache .dha-cache
```

When a guide is upgraded, compare profiles and find affected mappings:

```go
changes := profiles.DiffProfiles(oldProfile, newProfile)
impacts := adapter.CheckGuideUpgrade(newProfile)
```

Changes are labelled `ADDED_MANDATORY`, `CARDINALITY_TIGHTENED`,
`BINDING_CHANGED` (all breaking) and `REMOVED_ELEMENT`.

---

## 6. Troubleshooting checklist

| Symptom | Likely cause / fix |
|---|---|
| `valid: false` with `REQUIRED_FIELD_MISSING` | Add the field to your input record or mapping; check `required: true` rules. |
| `PROFILE_RESOLUTION_ERROR` mentioning a typo | Use the suggested guide/profile name. Guide aliases such as `fhir.kenyaClaimsIG` are accepted. |
| `PACKAGE_UNAVAILABLE` | Re-run the preparation script for `KENYA_FHIR_PACKAGE_CACHE` and restart the service or recreate the adapter. For development, you can also start with embedded definitions. |
| Everything is a warning, `valid: true` | Draft or CI-build notices are informational. Check `guide_status` and `build_maturity`. |
| Ambiguous profile for an EMS Observation | Set `profile` explicitly in the mapping or validation request. |
| A required binding fails | Register the exact system/code pair with `adapter.Terminology().RegisterValueSet(...)` if you are licensed to use it, or fix the source code. |
| First request is slow | Warm the guides at startup (see above). |

---

## Performance notes (optional)

Measure repeated Core Patient validation and strict eClaims transformation
after guide compilation with the package cache used by your deployment.

```bash
go test -p 1 -run '^$' -bench '^(BenchmarkKenyaCorePatient|BenchmarkKenyaEClaimsTransform)$' \
  -benchmem -benchtime=2s -count=3 ./validation ./engine
```

Compare both time and bytes allocated per operation. These benchmarks measure
local transformation and validation. Database access and network round trips
need their own measurements.
