package validation

import (
	"testing"

	"github.com/mwangigitau/kenya-fhir/internal/limits"
)

func TestVisitReferencesDepthLimit(t *testing.T) {
	root := map[string]any{}
	cur := root
	for i := 0; i < 5000; i++ {
		child := map[string]any{"reference": "Patient/1"}
		cur["child"] = child
		cur = child
	}
	visits := 0
	visitReferences(root, func(string) { visits++ })
	if visits == 0 || visits > limits.MaxJSONDepth+1 {
		t.Fatalf("visited %d references, expected 1..%d", visits, limits.MaxJSONDepth+1)
	}
}
