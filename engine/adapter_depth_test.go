package engine

import (
	"testing"

	"github.com/villefridus-ii-gitau/kenya-fhir/internal/limits"
)

func TestRewriteReferencesDepthLimit(t *testing.T) {
	root := map[string]any{}
	cur := root
	for i := 0; i < 5000; i++ {
		child := map[string]any{"reference": "Patient/1"}
		cur["child"] = child
		cur = child
	}
	rewriteReferences(root, map[string]string{"Patient/1": "urn:uuid:rewritten"})
	rewritten := 0
	for node := root; ; {
		if node["reference"] == "urn:uuid:rewritten" {
			rewritten++
		}
		child, ok := node["child"].(map[string]any)
		if !ok {
			break
		}
		node = child
	}
	if rewritten == 0 || rewritten > limits.MaxJSONDepth+1 {
		t.Fatalf("rewrote %d references, expected 1..%d", rewritten, limits.MaxJSONDepth+1)
	}
}
