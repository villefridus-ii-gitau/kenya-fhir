# Kenya FHIR R4 skill

## Trigger
Use when adding profiles, mappings, terminology, validation rules or exchange clients.

## Workflow
1. Read `docs/mapping-guide.md` and `docs/schema-validation.md`.
2. Keep mapping code declarative and versioned by guide/version.
3. Validate deeply nested resources with bounded traversal; add depth-limit tests.
4. Exchange clients must send stable idempotency keys and fail loudly when unconfigured.
5. Add conformance fixtures for every new profile and a misuse test for malformed input.
6. Run `go test -p 2 ./...` and `go test -race -p 1 ./...`.

## References
- `docs/DESIGN-DOC-TEMPLATE.md`, `docs/audit-checklists/RELEASE_GATE.md`
- `validation/`, `mapping/`, `exchange/`, `profiles/`
