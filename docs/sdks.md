# SDK Guides (Go, Python, TypeScript)

## Go SDK (`sdk/go`)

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

See runnable Go examples in:
- [`examples/go/mode_a_transform/main.go`](../examples/go/mode_a_transform/main.go)
- [`examples/go/schema_validation/main.go`](../examples/go/schema_validation/main.go)
- [`examples/go/mode_b_managed/main.go`](../examples/go/mode_b_managed/main.go)

---

## Python SDK (`sdk/python`)

The Python SDK has zero mandatory third-party dependencies (it uses PyYAML if installed, otherwise its built-in YAML subset parser) and supports two modes:

1. **Standalone Mode A** (default): Transforms and validates directly in Python using local mapping specs.
2. **Remote Engine Mode**: Pass `engine_url="http://localhost:8080"` to delegate `to_fhir`, `from_fhir`, and `validate` to a running `kenya-fhir serve` instance (giving Python apps access to the full Go validation engine, live `.tgz` package registry, and all profiles).

```python
from kenya_fhir import FHIRAdapter

# Standalone Mode A
adapter = FHIRAdapter(guide="core", version="1.0.0", mappings="./examples/mappings", strict=True)
fhir_res = adapter.to_fhir("patient_mapping", {
    "patient_id": "P10023",
    "full_name": "Jane Wanjiku",
    "birth_date": "1995-06-10",
    "gender": "female",
})
back = adapter.from_fhir("patient_mapping", fhir_res)

# Or Remote Engine Mode
remote = FHIRAdapter(guide="core", engine_url="http://localhost:8080")
```

See [`examples/python/quickstart.py`](../examples/python/quickstart.py).

---

## TypeScript SDK (`sdk/typescript`)

`KenyaFHIRClient` wraps the Go service's REST endpoints using standard `fetch`:

```ts
import { KenyaFHIRClient } from '../../sdk/typescript/index.ts';

const client = new KenyaFHIRClient('http://localhost:8080');
const guides = await client.listGuides();
const transformed = await client.toFHIR('patient_mapping', {
  patient_id: 'P10023',
  full_name: 'Jane Wanjiku',
  birth_date: '1995-06-10',
  gender: 'female',
});
const validation = await client.validate('core', transformed.resource, 'kenya-core-patient');
```

See [`examples/typescript/quickstart.ts`](../examples/typescript/quickstart.ts).
