# SDK Guides (Go, Python, TypeScript)

## Go SDK (root package — one-shot functions)

Import `github.com/kenya-fhir/kenya-fhir`. All validation is local; no network
call and no server are needed.

```go
package main

import (
    "fmt"
    kenyafhir "github.com/kenya-fhir/kenya-fhir"
)

func main() {
    mapping := []byte(`
name: patient_mapping
guide: core
resource: Patient
profile: kenya-core-patient
id_field: patient_id
fields:
  patient_id:
    target: id
  full_name:
    targets:
      - target: name[0].text
      - target: name[0].family
        transform: split_name_family
`)
    res, err := kenyafhir.Transform(mapping, map[string]any{
        "patient_id": "P10023",
        "full_name":  "Jane Wanjiku",
    }, kenyafhir.WithStrictValidation(false))
    if err != nil {
        panic(err)
    }
    fmt.Println(string(res.JSON))
}
```

Other one-shot helpers: `TransformJSON`, `TransformFile`, `FromFHIR`,
`Validate`, `ValidateJSON`, `ComposeBundle`, `ParseMapping`, `LoadMappingsDir`
and `ToOperationOutcome`. Options: `WithGuide`, `WithVersion`,
`WithStrictValidation` and `WithPackageCache`. Parsed mappings and adapters are
cached (bounded and concurrency-safe) so repeated calls do not reparse the
mapping or recompile a guide. `BundleItem.Mapping` also accepts inline YAML/JSON.

## Go SDK (`sdk/go`, stateful adapter)

Import `github.com/kenya-fhir/kenya-fhir/sdk/go`:

```go
package main

import (
    "fmt"
    kenyafhir "github.com/kenya-fhir/kenya-fhir/sdk/go"
)

func main() {
    adapter, err := kenyafhir.NewAdapter(kenyafhir.Config{
        Guide:       kenyafhir.GuideCore,
        Version:     "1.0.0",
        MappingsDir: "./examples/mappings",
    })
    if err != nil {
        panic(err)
    }
    res, err := adapter.ToFHIR("patient_mapping", map[string]any{
        "patient_id": "P10023",
        "sha_number": "SHA-900123",
        "full_name":  "Jane Wanjiku",
        "birth_date": "1995-06-10",
        "gender":     "female",
    })
    if err != nil {
        panic(err)
    }
    fmt.Println(string(res.JSON))
}
```

Set `StrictValidation` on the adapter to reject invalid FHIR before returning either direction of a mapping. Set `PackageCache` to the prepared dependency directory. Hold the adapter for the lifetime of the service. [Dependency setup](schema-validation.md)

Runnable Go examples include
- [`examples/go/mode_a_transform/main.go`](../examples/go/mode_a_transform/main.go)
- [`examples/go/schema_validation/main.go`](../examples/go/schema_validation/main.go)
- [`examples/go/mode_b_managed/main.go`](../examples/go/mode_b_managed/main.go)

---

## Python SDK (`sdk/python`)

With local mappings, Python transforms application dictionaries in process. Validation and strict transformations use a persistent local `kenya-fhir validate-stream` subprocess. Build the CLI and place it on `PATH` or set `KENYA_FHIR_CLI` to its absolute path. The process inherits `KENYA_FHIR_PACKAGE_CACHE`. Reuse the adapter and call `close()` when its work is complete. Mapping files use PyYAML when available and the bundled YAML subset parser otherwise.

With `engine_url`, the adapter delegates mapping and validation to the Go HTTP service. Set `api_token` for an authenticated service. Both Python and TypeScript require HTTPS outside loopback and refuse redirects.

```python
from kenya_fhir import FHIRAdapter

# Standalone Mode A
adapter = FHIRAdapter(guide="core", version="1.0.0", mappings="./examples/mappings", strict=True)
fhir_res = adapter.to_fhir("patient_mapping", {
    "patient_id": "P10023",
    "sha_number": "SHA-900123",
    "full_name": "Jane Wanjiku",
    "birth_date": "1995-06-10",
    "gender": "female",
})
back = adapter.from_fhir("patient_mapping", fhir_res)
adapter.close()

# Or Remote Engine Mode
remote = FHIRAdapter(guide="core", engine_url="http://localhost:8080")
```

See [`examples/python/quickstart.py`](../examples/python/quickstart.py).

---

## TypeScript SDK (`sdk/typescript`)

`KenyaFHIRClient` uses the standard `fetch` API. Its optional second constructor argument is the bearer token.

```ts
import { KenyaFHIRClient } from '../../sdk/typescript/index.ts';

const client = new KenyaFHIRClient('http://localhost:8080');
const guides = await client.listGuides();
const transformed = await client.toFHIR('patient_mapping', {
  patient_id: 'P10023',
  sha_number: 'SHA-900123',
  full_name: 'Jane Wanjiku',
  birth_date: '1995-06-10',
  gender: 'female',
});
const validation = await client.validate('core', transformed.resource, 'kenya-core-patient');
```

See [`examples/typescript/quickstart.ts`](../examples/typescript/quickstart.ts).
