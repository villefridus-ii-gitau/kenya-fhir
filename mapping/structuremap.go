package mapping

import (
	"fmt"
	"sort"
	"strings"

	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
)

// ExportStructureMap converts a declarative MappingSpec into an HL7 FHIR R4 StructureMap resource.
// It returns nil for a nil spec so malformed callers cannot panic.
func ExportStructureMap(spec *MappingSpec, prof *profiles.ProfileDefinition) map[string]any {
	if spec == nil {
		return nil
	}
	targetProfileURL := ""
	targetResource := spec.Resource
	if prof != nil {
		targetProfileURL = prof.CanonicalURL
		if targetResource == "" {
			targetResource = prof.ResourceType
		}
	}

	fieldNames := make([]string, 0, len(spec.Fields))
	for k := range spec.Fields {
		fieldNames = append(fieldNames, k)
	}
	sort.Strings(fieldNames)

	rules := make([]any, 0, len(fieldNames))
	for _, fieldName := range fieldNames {
		fm := spec.Fields[fieldName]
		for idx, tr := range fm.Rules() {
			ruleName := fieldName
			if idx > 0 {
				ruleName = fmt.Sprintf("%s_%d", fieldName, idx)
			}
			cleanTarget := stripBrackets(tr.Target)
			targetObj := map[string]any{
				"context":     "tgt",
				"contextType": "variable",
				"element":     cleanTarget,
			}
			if tr.Transform != "" {
				targetObj["transform"] = mapTransformToFHIR(tr.Transform)
				targetObj["parameter"] = []any{map[string]any{"valueId": "v"}}
			} else {
				targetObj["transform"] = "copy"
				targetObj["parameter"] = []any{map[string]any{"valueId": "v"}}
			}

			rules = append(rules, map[string]any{
				"name": ruleName,
				"source": []any{
					map[string]any{
						"context":  "src",
						"element":  fieldName,
						"variable": "v",
					},
				},
				"target": []any{targetObj},
			})
		}
	}

	structures := []any{
		map[string]any{
			"url":   "https://fhir.dha.go.ke/StructureDefinition/SourceRecord",
			"mode":  "source",
			"alias": "SourceRecord",
		},
	}
	if targetProfileURL != "" {
		structures = append(structures, map[string]any{
			"url":   targetProfileURL,
			"mode":  "target",
			"alias": targetResource,
		})
	}

	return map[string]any{
		"resourceType": "StructureMap",
		"id":           spec.Name,
		"url":          "https://fhir.dha.go.ke/StructureMap/" + spec.Name,
		"name":         spec.Name,
		"status":       "active",
		"structure":    structures,
		"group": []any{
			map[string]any{
				"name":     spec.Name + "_group",
				"typeMode": "none",
				"input": []any{
					map[string]any{"name": "src", "type": "SourceRecord", "mode": "source"},
					map[string]any{"name": "tgt", "type": targetResource, "mode": "target"},
				},
				"rule": rules,
			},
		},
	}
}

// ImportStructureMap converts an HL7 FHIR R4 StructureMap resource into a MappingSpec.
func ImportStructureMap(sm map[string]any) (*MappingSpec, error) {
	if normalized, err := normalizeFHIRValue(sm); err == nil {
		if m, ok := normalized.(map[string]any); ok {
			sm = m
		}
	}
	if sm["resourceType"] != "StructureMap" {
		return nil, fmt.Errorf("expected resourceType StructureMap, got %v", sm["resourceType"])
	}
	name, _ := sm["name"].(string)
	if name == "" {
		name, _ = sm["id"].(string)
	}
	if name == "" {
		return nil, fmt.Errorf("StructureMap missing name/id")
	}

	spec := &MappingSpec{
		Name:   name,
		Guide:  profiles.GuideCore,
		Fields: make(map[string]FieldMapping),
	}

	if structs, ok := sm["structure"].([]any); ok {
		for _, item := range structs {
			s, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if s["mode"] == "target" {
				if u, ok := s["url"].(string); ok {
					spec.Profile = u
				}
				if alias, ok := s["alias"].(string); ok {
					spec.Resource = alias
				}
			}
		}
	}

	groups, _ := sm["group"].([]any)
	for _, gi := range groups {
		g, ok := gi.(map[string]any)
		if !ok {
			continue
		}
		if inputs, ok := g["input"].([]any); ok && spec.Resource == "" {
			for _, in := range inputs {
				if im, ok := in.(map[string]any); ok && im["mode"] == "target" {
					if t, ok := im["type"].(string); ok {
						spec.Resource = t
					}
				}
			}
		}
		rules, _ := g["rule"].([]any)
		for _, ri := range rules {
			r, ok := ri.(map[string]any)
			if !ok {
				continue
			}
			sources, _ := r["source"].([]any)
			targets, _ := r["target"].([]any)
			if len(sources) == 0 || len(targets) == 0 {
				continue
			}
			if len(sources) > 1 || len(targets) > 1 {
				ruleName, _ := r["name"].(string)
				return nil, fmt.Errorf("StructureMap rule %q has %d sources and %d targets; only one-to-one rules can be imported", ruleName, len(sources), len(targets))
			}
			srcObj, _ := sources[0].(map[string]any)
			tgtObj, _ := targets[0].(map[string]any)
			srcEl, _ := srcObj["element"].(string)
			tgtEl, _ := tgtObj["element"].(string)
			if srcEl == "" || tgtEl == "" {
				continue
			}
			tr, _ := tgtObj["transform"].(string)
			specTransform := mapFHIRTransformToSpec(tr)
			newRule := TargetRule{
				Target:    tgtEl,
				Transform: specTransform,
			}
			if existing, exists := spec.Fields[srcEl]; exists {
				rules := existing.Rules()
				rules = append(rules, newRule)
				spec.Fields[srcEl] = FieldMapping{Targets: rules}
			} else {
				spec.Fields[srcEl] = FieldMapping{
					Target:    tgtEl,
					Transform: specTransform,
				}
			}
		}
	}

	if err := ValidateTransforms(spec); err != nil {
		return nil, fmt.Errorf("importing StructureMap %q: %w", name, err)
	}
	return spec, nil
}

func stripBrackets(path string) string {
	var b strings.Builder
	skip := false
	for _, r := range path {
		if r == '[' {
			skip = true
			continue
		}
		if r == ']' {
			skip = false
			continue
		}
		if !skip {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func mapTransformToFHIR(t string) string {
	switch t {
	case "date", "datetime":
		return "dateOp"
	case "reference":
		return "reference"
	case "codeable_concept":
		return "cc"
	case "coding":
		return "c"
	default:
		return "copy"
	}
}

func mapFHIRTransformToSpec(t string) string {
	switch t {
	case "", "copy":
		return ""
	case "dateOp":
		return "date"
	case "cc":
		return "codeable_concept"
	case "c":
		return "coding"
	default:
		return t
	}
}
