# Schema & Conformance Validation Guide

`kenya-fhir` provides four complementary layers of schema and conformance validation:

1. **FHIR R4 Resource & Bundle Validation** (`validation.Validator`)
2. **Mapping Specification Schema Validation** (`examples/schemas/mapping-spec.schema.json`)
3. **Mode B Source Database Schema Discovery** (`sources.Connector.DiscoverSchema`)
4. **DHA Package Auditing & Upgrade Impact Detection** (`profiles.PackageManager`, `profiles.DiffProfiles`)

---

## 1. FHIR R4 Resource & Bundle Validation

The native validator loads the published FHIR R4 4.0.1 StructureDefinitions, extensions and terminology from the selected guide’s archive. It checks base resource structure, profile cardinality, slicing, fixed and pattern values, FHIRPath invariants and terminology bindings. Each guide has its own validation context because the publishers reuse some terminology URLs with different contents. A local application ConceptMap translates source codes during mapping. Published ValueSets determine whether the resulting coding meets a profile binding. [DHA Core Patient](https://fhir.dha.go.ke/ig/core/StructureDefinition-kenya-core-patient.html)

Select a profile by ID or canonical URL, including a version suffix when required. The validator also reads `meta.profile`. To check a supporting resource that makes no national conformance claim, pass its base canonical explicitly, for example `http://hl7.org/fhir/StructureDefinition/Patient`. The result identifies that base profile. When multiple profiles apply to a resource type such as an EMS Observation, supply the intended profile explicitly. Bundles are checked for entry structure, declared entry profiles and internal UUID references. A validation error makes `valid` false. Warnings and information include draft guide status and the publisher’s `notForPublication` flag.

### Installing the pinned dependencies

```bash
python3 scripts/prepare_fhir_packages.py .dha-cache/hl7
export KENYA_FHIR_PACKAGE_CACHE="$PWD/.dha-cache/hl7"
```

For an offline installation, supply `--archives DIR` with the locked `name#version.tgz` files. Use a cache prepared by a trusted build and mount it read-only in the application. In Go, `engine.Config.PackageCache` overrides the environment setting. Dependencies are loaded on first use of a guide.

| Reported dependency mode | Definitions used |
|---|---|
| `pinned-cache` | The selected DHA package and its locked HL7 and DICOM dependencies. A missing or incomplete package returns `PACKAGE_UNAVAILABLE`. |
| `embedded-r4` | The selected DHA package and the R4 definitions embedded in the native engine. This supports local development without the external package cache. |

A required binding that the terminology engine reports as unresolved produces an error. A Go application with an authorized external ValueSet expansion can register its exact canonical and system/code pairs through `adapter.Terminology().RegisterValueSet` before serving requests. Each adapter keeps those additions private. Checking terminology licensing and verifying identifiers against live national registries are deployment concerns. A successful result describes the supplied resource and the installed artifacts. [Dependency lock](../profiles/dependency-lock.json)

Reuse a long-lived adapter. To move guide loading out of the first request, call `adapter.Validator().PrepareGuide(ctx, guide, version)` at startup or run `serve --warm-guides core,eclaims` with the guides your service uses. The Go, Python and HTTP interfaces use the same local conformance engine. Use `ValidateContext` to propagate Go request cancellation. The benchmarks measure repeated Kenya Core Patient validation and strict eClaims transformation after each guide has loaded.

```bash
go test -p 1 -run '^$' -bench '^(BenchmarkKenyaCorePatient|BenchmarkKenyaEClaimsTransform)$' -benchmem -benchtime=2s -count=3 ./validation ./engine
```

With the pinned cache, Go 1.27.4 and an Intel Core i5-8500 on Linux/amd64, the median of three runs was 0.250 ms for a Kenya Core Patient validation and 1.321 ms for a strict eClaims transformation. They allocated approximately 74 KiB and 451 KiB per operation, respectively. These single-process benchmarks exclude guide startup, database access and network latency.

On the same host the standalone server started with `--strict --warm-guides core` and served authenticated HTTPS on loopback. Four persistent connections submitted the supplied `valid_patient_fhir.json` to `/v1/validate`. All 6,000 timed requests validated. Across three runs of 2,000 requests, median throughput was 2,907 requests per second and the median of the three 95th-percentile latencies was 2.24 ms. A fresh process reached authenticated readiness in 2.06 seconds with the dependency files already in the OS cache. Peak server resident memory was 351 MiB with Core loaded. Additional guides and larger Bundles have different memory and latency costs.

### Checks against the publisher examples

The package inventory test resolves every resource profile and extension by canonical and version and verifies its snapshot. The example sweep uses the profile specified in the official guide or the example’s `meta.profile`. Supporting examples that declare neither use their base FHIR R4 profile.

```bash
python3 scripts/check_fhir_examples.py --cli ./bin/kenya-fhir --details
```

The following results use the pinned packages with no additional local terminology expansions. The script exits with an error if an example’s expected outcome changes, a documented terminology issue changes, or the validator loads a different dependency mode.

| Guide | Accepted | Labeled invalid and rejected | Other examples rejected |
|---|---:|---:|---:|
| Core | 33 | 0 | 2 |
| eClaims | 31 | 0 | 8 |
| EMS | 19 | 6 | 0 |
| eRx | 19 | 8 | 2 |
| KPS | 31 | 0 | 0 |
| NCCP | 55 | 0 | 0 |
| **Total** | **188** | **14** | **12** |

All 14 examples labeled invalid produced conformance errors. Two Core examples require external terminology for a Condition or DocumentReference. Eight eClaims examples contain item codings that fail their required ValueSet binding. Two eRx examples give a display for a substitution code that differs from the published CodeSystem. The sweep reports the affected example names and issue codes. [DHA guides and published packages](https://fhir.dha.go.ke/ig/core/)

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

- The SQL connector scopes metadata discovery to the configured schema. The default is `public` for PostgreSQL and the connection’s current database or schema for MySQL, SQL Server and Oracle. It uses the SQLite catalog for attached databases and Oracle’s `ALL_TAB_COLUMNS` for Oracle.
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
