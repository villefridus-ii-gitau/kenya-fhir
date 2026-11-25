package mapping

import (
	"testing"
)

func TestCloneValueDepthLimit(t *testing.T) {
	root := map[string]any{}
	cur := root
	for i := 0; i < 5000; i++ {
		child := map[string]any{"value": "leaf"}
		cur["child"] = child
		cur = child
	}
	clone := cloneValue(root)
	if clone == nil {
		t.Fatal("expected a cloned value")
	}
}
