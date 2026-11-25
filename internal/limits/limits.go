// Package limits defines shared bounds applied to caller-controlled data.
package limits

// MaxJSONDepth bounds recursion while walking decoded JSON/FHIR values.
// A request body capped at a few megabytes can still contain tens of thousands
// of nested objects; walking those without a limit can exhaust the stack.
// Real FHIR resources are only a handful of levels deep.
const MaxJSONDepth = 64
