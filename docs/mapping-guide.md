# Declarative mapping guide (write your first mapping)

A **mapping** is a small YAML or JSON file that answers one question:

> "When my application field `full_name` arrives, where should it go in the FHIR resource?"

You do not write Go code to map fields. You describe the mapping once, and the
engine uses it in both directions: `ToFHIR` (application → FHIR) and `FromFHIR`
(FHIR → application). The formal schema is
[`examples/schemas/mapping-spec.schema.json`](../examples/schemas/mapping-spec.schema.json).

New words? See the [glossary](glossary.md).

---

## 1. Your first mapping, line by line

Create a file called `patient_mapping.yaml`:

```yaml
name: patient_mapping        # 1. name you will use in code / CLI
guide: core                  # 2. which Kenya DHA guide to validate against
version: "1.0.0"             # 3. optional exact version pin
resource: Patient            # 4. the FHIR resourceType to produce
profile: kenya-core-patient  # 5. optional, more specific rulebook
id_field: patient_id         # 6. optional: use this field as the resource id

fields:                      # 7. the actual field-by-field instructions
  patient_id:
    target: id
  sha_number:
    target: identifier[shaNumber].value
  full_name:
    targets:
      - target: name[0].text
      - target: name[0].given
        transform: split_name_given
      - target: name[0].family
        transform: split_name_family
  birth_date:
    target: birthDate
    transform: date
  gender:
    target: gender
    concept_map: kenya-gender
```

What each numbered line means:

1. **`name`** — how you refer to this mapping later: `adapter.ToFHIR("patient_mapping", record)`.
2. **`guide`** — one of `core`, `eclaims`, `kps`, `erx`, `ems`, `nccp`. Aliases like
   `fhir.kenyaClaimsIG` also work. A typo produces `did you mean "core"?`.
3. **`version`** — optional. Leave it out to use the installed version.
4. **`resource`** — the FHIR resource type. You may specify `profile` instead if
   the profile already implies it.
5. **`profile`** — optional but recommended when the guide has several profiles
   for the same resource type. You can use a short ID, a canonical URL, or a
   `resourceType` when only one profile exists.
6. **`id_field`** — a convenience: copy this application field into the FHIR
   `id`. You can also set `id` directly in `fields` if you prefer.
7. **`fields`** — each key is a field in *your* record. Under it, `target` is a
   single destination, or `targets` is a list of destinations.

Apply it:

```bash
./bin/kenya-fhir to-fhir \
  --guide core \
  --mappings ./examples/mappings \
  --mapping patient_mapping \
  --input ./examples/sample_patient.json
```

The same file is already included at
[`examples/mappings/patient_mapping.yaml`](../examples/mappings/patient_mapping.yaml).

---

## 2. Understanding `target` paths

A target path is like an address inside the FHIR JSON. Read it left to right.

| Path | What it means |
|---|---|
| `id` | The top-level `"id"` field. |
| `birthDate` | The top-level `"birthDate"` field. |
| `name[0].family` | The `family` key of the first object in the `name` array. |
| `identifier[0].value` | The `value` key of the first object in `identifier`. |
| `meta.tag[0].code` | Nested objects and arrays can be chained. |
| `identifier[shaNumber].value` | A **named slice**: the identifier whose `system` is the SHA identifier URL. The engine sets that `system` for you. |
| `extension[citizenship]` | A named extension: the engine sets the extension `url` for you. |

Available Kenya identifier slice names:

| Slice name | System URL |
|---|---|
| `shaNumber` | `https://fhir.dha.go.ke/fhir/identifier/shanumber` |
| `nationalId` | `https://fhir.dha.go.ke/fhir/identifier/nationalid` |
| `phoneNumber` | `https://fhir.dha.go.ke/fhir/identifier/phonenumber` |
| `householdNumber` | `https://fhir.dha.go.ke/fhir/identifier/householdnumber` |
| `mflCode` | `https://fhir.dha.go.ke/fhir/identifier/mflcode` |
| `kmpdc` | `https://fhir.dha.go.ke/fhir/identifier/kmpdc` |

Two more useful tricks:

- **Explicit system**: add `system: https://example.org/my-system` to a rule to
  tag an `identifier[0]` or slice yourself.
- **Dot-path source fields**: a field named `demographics.dob` reads a nested
  key from your input record, and `FromFHIR` rebuilds the nested object.

---

## 3. One field, several destinations

Real records often need to be split. Use `targets`:

```yaml
full_name:
  targets:
    - target: name[0].text          # keep the whole string
    - target: name[0].given
      transform: split_name_given   # "Jane"
    - target: name[0].family
      transform: split_name_family  # "Wanjiku"
```

When **all** rules use `split_name_given` or `split_name_family`, `FromFHIR`
knows to join the pieces back into one `full_name`.

---

## 4. Built-in transforms

A transform is a small, predictable value change. If you misspell one (for
example `transfrom` or `lowerr`), the mapping is rejected at parse time with a
suggestion — it is never silently ignored.

| Transform | `ToFHIR` does | `FromFHIR` does |
|---|---|---|
| *(none)* / `identity` | Copies the value through. With `reference_resource`, wraps it as `{"reference": "Patient/123"}`. | Copies through, or extracts the ID from a reference. |
| `date` | Normalises `YYYY-MM-DD`, `DD/MM/YYYY`, `YYYY/MM/DD`, RFC3339, `YYYY-MM`, `YYYY` into a FHIR date. | Returns the date string. |
| `datetime` | Normalises to UTC RFC3339 (`YYYY-MM-DDTHH:MM:SSZ`). | Returns the `dateTime` string. |
| `lower` / `upper` / `trim` | Trims whitespace and changes case. | Returns the string. |
| `kenya_phone` | Turns `0712345678`, `01…` or `254…` into `+254…`. | Returns the phone string. |
| `split_name_given` | All tokens except the last, as a list. | Joins the list with spaces. |
| `split_name_family` | The final token. | Returns the family name. |
| `reference` | Produces `{"reference": "<Resource>/<id>"}`. Existing `/` or `urn:uuid:` values are preserved. | Extracts the trailing ID. |
| `codeable_concept` | Produces `{"coding": [{"code": ..., "system": ...}], "text": ...}`. | Extracts `code` (or reverse-translates). |
| `coding` | Produces `{"code": ..., "system": ...}`. | Extracts `code` (or reverse-translates). |
| `money_kes` | Produces `{"value": 123.45, "currency": "KES"}`. | Extracts the numeric `value`. |

---

## 5. Clinical codes: `concept_map`

Application databases often store short local codes (`F`, `IPD`). FHIR needs
standard codes. A `concept_map` is an approved lookup table:

```yaml
gender:
  target: gender
  concept_map: kenya-gender
```

Bundled maps:

| Name | Purpose |
|---|---|
| `kenya-gender` | `M`/`F`/`MALE`/`FEMALE`/`male`/`female`/`other`/`unknown` → administrative gender codes. |
| `sha-claim-type` | `inpatient`, `outpatient`, `pharmacy`, … → claim-type codes. |
| `eclaims-claim-type` | The same ideas using the eClaims CodeSystem. |

If a code is missing, the library returns
`ErrUnmappedClinicalCode` with a suggestion (for example `femal` → `female`).
It will **never invent** a clinical meaning. You can register your own approved
map through `adapter.Terminology().RegisterConceptMap(...)` (Go) or
`adapter.register_concept_map(...)` (Python).

---

## 6. Defaults, required fields and missing values

```yaml
defaults:                    # applied to every resource, in sorted order
  status: active
  use: claim

fields:
  patient_id:
    target: patient
    transform: reference
    reference_resource: Patient
    required: true           # fail if the source field is missing
  claim_type:
    target: type
    default: claim           # use this when the source field is empty
```

Rules:

- A field that is absent, `null` or `""` is skipped, unless it has a `default`
  or `required: true`.
- `required: true` produces a clear error naming the source field and target.
- `defaults` are written before fields, so fields can override them.

If you want to keep FHIR data your mapping does not use, set
`preserve_unmapped: true`. `FromFHIR` then places it under `_unmapped_fhir`.

---

## 7. Common mistakes and what you will see

| Mistake | What happens |
|---|---|
| `guide: coree` | Error: `unknown Kenya DHA implementation guide "coree" (did you mean "core"?)`. It never silently falls back to base R4. |
| `profile: kenya-core-paitent` | Error with a suggestion for `kenya-core-patient`. |
| `transform: lowerr` | Mapping is rejected immediately with `did you mean "lower"?`. |
| `concept_map: kenya-gende` | Error naming the map and suggesting `kenya-gender`. |
| A path such as `identifier[` | Parse error explaining the malformed bracket. |
| Array index above 1023 or more than 64 path segments | Rejected with a size-limit error. |
| `guide` missing | Uses the guide selected by your program (the adapter's guide, or `WithGuide`); `core` only when none is selected. It never silently overrides your selection. |
| Misspelled key such as `targte:` or `guid:` | Parse error naming the key (with a suggestion). Mapping files decode strictly — unknown keys are never ignored. |
| `resource` and `profile` both missing | Error: the mapping must specify one. |

---

## 8. FHIR `StructureMap` interoperability

You can export a registered mapping as a standard HL7 FHIR R4 `StructureMap`
resource, or import one back into a mapping spec:

```go
sm, err := adapter.ExportStructureMap("patient_mapping") // Go map
spec, err := mapping.ImportStructureMap(sm)              // *mapping.MappingSpec
```

Via the CLI or HTTP:

```bash
./bin/kenya-fhir structuremap --mappings ./examples/mappings --mapping patient_mapping
curl -s "http://localhost:8080/v1/structuremap?mapping=patient_mapping"
```

For the full field-by-field reference, see the
[JSON schema](../examples/schemas/mapping-spec.schema.json) and the bundled
mappings in [`examples/mappings/`](../examples/mappings/).
