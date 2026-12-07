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
	// Over-deep values must never clone to a shared reference into the
	// caller's data: cloneValue reports failure as nil and the checked
	// variant returns an error.
	if clone := cloneValue(root); clone != nil {
		t.Fatal("expected nil clone for over-deep value (aliasing is a leak)")
	}
	if _, err := cloneValueErr(root, 0); err == nil {
		t.Fatal("expected depth error from cloneValueErr")
	}
	// A cyclic value terminates at the depth limit instead of recursing forever.
	cyclic := map[string]any{}
	cyclic["self"] = cyclic
	if _, err := cloneValueErr(cyclic, 0); err == nil {
		t.Fatal("expected depth error for cyclic value")
	}
}
