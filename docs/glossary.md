# Glossary (start here if a word is unfamiliar)

You do not need to memorise these. Refer back whenever a document uses a term
you do not recognise.

| Word | Plain-English meaning |
|---|---|
| **FHIR** | *Fast Healthcare Interoperability Resources*. A standard way to shape health data so different systems can exchange it. A FHIR "resource" is one JSON object such as a `Patient`, `Claim` or `Bundle`. |
| **FHIR R4** | The fourth released version of FHIR, which the Kenya DHA guides use. |
| **Resource** | A single FHIR object. It always has a `resourceType`, for example `"resourceType": "Patient"`. |
| **Bundle** | A container that groups several resources, often used to submit a transaction. Each entry can carry a `fullUrl` and a `request` method. |
| **Implementation Guide (IG)** | A rulebook that says how a country or organisation uses FHIR. Kenya's DHA publishes six of them. In this library they are selected by an ID like `core`. |
| **Guide ID** | The short name of a guide: `core`, `eclaims`, `kps`, `erx`, `ems`, `nccp`. You will also see aliases such as `fhir.kenyaClaimsIG`; those resolve to the same guide. |
| **Profile** | A more specific set of rules inside a guide. For example `kenya-core-patient` describes exactly how a Kenyan patient record should look. A profile has a canonical URL. |
| **Canonical URL** | The permanent web address that identifies a profile or terminology, e.g. `https://fhir.dha.go.ke/core/StructureDefinition/kenya-core-patient`. It is an identifier; the library does not need to download it. |
| **Mapping** | A small YAML or JSON file that says "take this field from my database and put it in that FHIR element". One mapping usually covers one resource type. |
| **Field / target** | In a mapping, the left side (`patient_id`) is your application field and the right side (`id`, `name[0].family`, ...) is the FHIR element it becomes. |
| **Transform** | A small helper that changes a value while mapping: `date` normalises a date, `kenya_phone` adds `+254`, `split_name_family` extracts a surname. |
| **ConceptMap** | An approved lookup table that translates a local code into a clinical code, e.g. `F` → `female`. The library refuses to invent codes that are not in the table. |
| **Slice** | A named variation of a repeating FHIR element, for example `identifier[shaNumber]` means "the identifier whose system is the SHA identifier system". |
| **Validation** | Checking a resource against the rules of a guide. The result contains `valid` (true/false) plus `issues` with severities `error`, `warning` and `information`. |
| **Strict validation** | A mode where validation errors become returned errors instead of just entries in a report. |
| **OperationOutcome** | A standard FHIR resource used to report validation problems. `ToOperationOutcome` converts a validation report into one. |
| **Mode A** | Using the library only for transformation and validation. No database connection required. |
| **Mode B** | Letting the library read from a database or file via a `Connector` and optionally submit bundles to an endpoint. |
| **Connector** | A plug-in that knows how to read a data source: `sql`, `nosql` or `generic` (CSV/JSON/in-memory). |
| **Exchange** | Sending a validated Bundle to a hospital, HIE or SHA HTTP endpoint. Stages are `sandbox`, `integration`, `certification`, `production`. |
| **HIE / SHA** | Health Information Exchange / Shared Health Record. National systems that receive data from facilities. |
| **MFL code** | Master Facility List code — the official identifier for a health facility, sent as `X-Facility-MFL` on exchange requests. |
| **Predefined route** | A ready-made HTTP path and method (for example `POST /v1/core/patients`) that already knows its guide, profile and mapping. |
| **Verification suite** | A YAML/JSON set of test cases that runs real records through your routes and checks the FHIR output. |

---

### A tiny example that ties the words together

```yaml
name: patient_mapping       # mapping name
guide: core                 # guide ID
resource: Patient           # FHIR resourceType
profile: kenya-core-patient # profile inside the guide
fields:
  gender:                   # application field
    target: gender          # FHIR element
    concept_map: kenya-gender  # approved local-code translation
```

Given `{"gender": "F"}`, the engine looks up `F` in the `kenya-gender`
ConceptMap and produces `"gender": "female"`. Validation then checks that the
resulting Patient satisfies the `kenya-core-patient` profile and tells you
whether anything is still missing.
