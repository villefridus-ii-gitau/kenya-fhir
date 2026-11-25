# Declarative Mapping Guide

Mappings define how application fields translate to and from Kenya-profiled HL7 FHIR R4 resources. Mapping files use YAML or JSON and conform to [`examples/schemas/mapping-spec.schema.json`](../examples/schemas/mapping-spec.schema.json).

## Top-Level Structure

```yaml
name: patient_mapping
guide: core                 # core | eclaims | kps | erx | ems | nccp
version: "1.0.0"            # optional IG version pin
resource: Patient           # FHIR R4 resourceType
profile: kenya-core-patient # profile ID, canonical URL, or resourceType
id_field: patient_id        # optional source field used to derive resource.id
preserve_unmapped: true     # when true, FromFHIR preserves unmapped FHIR keys in _unmapped_fhir
fields:
  patient_id:
    target: id
  sha_number:
    target: identifier[shaNumber].value
```

The example reads the resource ID from the hospital’s `patient_id` and the SHA identifier from a separate `sha_number` supplied by the source. Strict validation rejects a Patient missing the required identifier. Profile validation cannot establish whether a number was issued by SHA.

## Path & Slice Syntax

- **Nested objects**: `name[0].family`, `meta.tag[0].code`
- **Numeric array indexes**: `identifier[0].value`, `insurance[0].coverage`
- **Named Kenya slices**:
  - `identifier[shaNumber].value` -> automatically sets `system: "https://fhir.dha.go.ke/fhir/identifier/shanumber"`
  - `identifier[nationalId].value` -> `"https://fhir.dha.go.ke/fhir/identifier/nationalid"`
  - `identifier[phoneNumber].value` -> `"https://fhir.dha.go.ke/fhir/identifier/phonenumber"`
  - `identifier[householdNumber].value` -> `"https://fhir.dha.go.ke/fhir/identifier/householdnumber"`
  - `extension[citizenship]` / `extension[personWithDisability]` -> automatically resolves extension `url`
- **Explicit system**: Add `system: https://...` on a rule to tag a slice or numeric `identifier[0]` element explicitly.
- **Dot-path source fields**: Source keys such as `demographics.dob` look up nested objects in the input record and reconstruct nested objects in `FromFHIR`.

## Multi-Target Fields

One application field can populate multiple FHIR elements using `targets`:

```yaml
full_name:
  targets:
    - target: name[0].text
    - target: name[0].given
      transform: split_name_given
    - target: name[0].family
      transform: split_name_family
```

When all rules use `split_name_given` / `split_name_family`, `FromFHIR` automatically reassembles the full name string.

## Built-In Transforms

| Transform | Forward (`ToFHIR`) | Reverse (`FromFHIR`) |
|---|---|---|
| `identity` (default) | Passes value through (or wraps `reference_resource` if set) | Passes value through (or unwraps reference ID) |
| `date` | Normalizes `YYYY-MM-DD`, `DD/MM/YYYY`, `YYYY/MM/DD`, `RFC3339`, `YYYY-MM`, `YYYY` | Returns normalized date string |
| `datetime` | Normalizes to UTC `RFC3339` (`YYYY-MM-DDTHH:MM:SSZ`) | Returns `dateTime` string |
| `lower` / `upper` / `trim` | Trims whitespace and normalizes case | Returns string |
| `kenya_phone` | Converts `07...` / `01...` / `254...` to `+254...` | Returns normalized phone string |
| `split_name_given` | Extracts all tokens before the family name (or single token) into `[]any` | Joins array elements with spaces |
| `split_name_family` | Extracts the final whitespace-delimited token | Returns family name string |
| `reference` | Produces `{"reference": "<Resource>/<id>"}` (preserves existing `/` or `urn:uuid:`) | Extracts trailing `<id>` from `reference` |
| `codeable_concept` | Produces `{"coding": [{"code": ..., "system": ...}], "text": ...}` | Extracts `code` (or reverse-translates via `concept_map`) |
| `coding` | Produces `{"code": ..., "system": ...}` | Extracts `code` (or reverse-translates via `concept_map`) |
| `money_kes` | Produces `{"value": <float>, "currency": "KES"}` | Extracts numeric `value` |

## Clinical Terminology (`concept_map`)

When a field specifies `concept_map: <name>`, the engine translates local application codes using `terminology.Registry.Translate`. If a local code is absent from the approved `ConceptMap`, `ToFHIR` fails explicitly with `terminology.ErrUnmappedClinicalCode` rather than guessing clinical meaning.

The bundled ConceptMaps include
- `kenya-gender` (`M`/`F`/`MALE`/`FEMALE`/`male`/`female`/`other`/`unknown`)
- `eclaims-claim-type` for the eClaims guide’s claim-type CodeSystem
- `sha-claim-type` (`inpatient`/`outpatient`/`institutional`/`professional`/`pharmacy`/`vision`/`oral`)

## HL7 FHIR R4 `StructureMap` Interoperability

Export any registered mapping to an HL7 R4 `StructureMap` resource or import an existing `StructureMap`:

```go
sm, err := adapter.ExportStructureMap("patient_mapping")
spec, err := mapping.ImportStructureMap(sm)
```
