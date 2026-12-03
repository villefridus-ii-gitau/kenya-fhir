package validation

import (
	"testing"

	"github.com/villefridus-ii-gitau/kenya-fhir/internal/limits"
	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
)

func TestValidationRejectsExcessiveNesting(t *testing.T) {
	var nested any = "value"
	for i := 0; i < limits.MaxJSONDepth; i++ {
		nested = []any{nested}
	}
	v := NewValidatorWithPackageCache(nil, "")
	res := v.ValidateResource(profiles.GuideCore, "", "", map[string]any{"resourceType": "Bundle", "entry": nested})
	if res.Valid || res.Issues[len(res.Issues)-1].Code != "NESTING_TOO_DEEP" {
		t.Fatalf("expected depth error, got %+v", res)
	}
}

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
