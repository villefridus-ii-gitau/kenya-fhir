package mapping

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/villefridus-ii-gitau/kenya-fhir/internal/limits"
	"github.com/villefridus-ii-gitau/kenya-fhir/internal/strictdecode"
	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
)

// TargetRule defines a single target FHIR element mapping for a source field.
type TargetRule struct {
	Target            string `yaml:"target" json:"target"`
	Transform         string `yaml:"transform,omitempty" json:"transform,omitempty"`
	System            string `yaml:"system,omitempty" json:"system,omitempty"`
	ConceptMap        string `yaml:"concept_map,omitempty" json:"concept_map,omitempty"`
	ReferenceResource string `yaml:"reference_resource,omitempty" json:"reference_resource,omitempty"`
	Default           any    `yaml:"default,omitempty" json:"default,omitempty"`
	Required          bool   `yaml:"required,omitempty" json:"required,omitempty"`
}

// FieldMapping describes how one application field maps to one or more FHIR target paths.
type FieldMapping struct {
	Target            string       `yaml:"target,omitempty" json:"target,omitempty"`
	Targets           []TargetRule `yaml:"targets,omitempty" json:"targets,omitempty"`
	Transform         string       `yaml:"transform,omitempty" json:"transform,omitempty"`
	System            string       `yaml:"system,omitempty" json:"system,omitempty"`
	ConceptMap        string       `yaml:"concept_map,omitempty" json:"concept_map,omitempty"`
	ReferenceResource string       `yaml:"reference_resource,omitempty" json:"reference_resource,omitempty"`
	Default           any          `yaml:"default,omitempty" json:"default,omitempty"`
	Required          bool         `yaml:"required,omitempty" json:"required,omitempty"`
}

// Rules normalizes FieldMapping into a slice of TargetRule entries. When
// Targets are given, attributes set at field level (transform, system,
// concept_map, reference_resource, default, required) are inherited by any
// rule that leaves them unset, so a field-level transform is never silently
// dropped just because targets were itemized.
func (f FieldMapping) Rules() []TargetRule {
	if len(f.Targets) > 0 {
		rules := make([]TargetRule, len(f.Targets))
		copy(rules, f.Targets)
		for i := range rules {
			if rules[i].Transform == "" {
				rules[i].Transform = f.Transform
			}
			if rules[i].System == "" {
				rules[i].System = f.System
			}
			if rules[i].ConceptMap == "" {
				rules[i].ConceptMap = f.ConceptMap
			}
			if rules[i].ReferenceResource == "" {
				rules[i].ReferenceResource = f.ReferenceResource
			}
			if rules[i].Default == nil {
				rules[i].Default = f.Default
			}
			if !rules[i].Required {
				rules[i].Required = f.Required
			}
		}
		return rules
	}
	if f.Target != "" {
		return []TargetRule{
			{
				Target:            f.Target,
				Transform:         f.Transform,
				System:            f.System,
				ConceptMap:        f.ConceptMap,
				ReferenceResource: f.ReferenceResource,
				Default:           f.Default,
				Required:          f.Required,
			},
		}
	}
	return nil
}

// MappingSpec declares how an application data record maps bidirectionally to a Kenya FHIR profile.
type MappingSpec struct {
	Name             string                  `yaml:"name" json:"name"`
	Guide            profiles.GuideID        `yaml:"guide" json:"guide"`
	Version          string                  `yaml:"version,omitempty" json:"version,omitempty"`
	Resource         string                  `yaml:"resource" json:"resource"`
	Profile          string                  `yaml:"profile,omitempty" json:"profile,omitempty"`
	IDField          string                  `yaml:"id_field,omitempty" json:"id_field,omitempty"`
	PreserveUnmapped bool                    `yaml:"preserve_unmapped,omitempty" json:"preserve_unmapped,omitempty"`
	Defaults         map[string]any          `yaml:"defaults,omitempty" json:"defaults,omitempty"`
	Fields           map[string]FieldMapping `yaml:"fields" json:"fields"`
}

// ParseMapping parses a MappingSpec from YAML or JSON bytes. Decoding is
// strict: an unknown or misspelled key (for example "targte:" or "guid:")
// is an error rather than being silently ignored, and a field that ends up
// with no target is rejected instead of producing an empty resource.
func ParseMapping(data []byte) (*MappingSpec, error) {
	trimmed := strings.TrimSpace(string(data))
	var spec MappingSpec
	if strings.HasPrefix(trimmed, "{") {
		if err := strictdecode.JSON(data, &spec); err != nil {
			return nil, fmt.Errorf("parsing JSON mapping: %w", err)
		}
	} else {
		if err := strictdecode.YAML(data, &spec); err != nil {
			return nil, fmt.Errorf("parsing YAML mapping: %w", err)
		}
	}
	if spec.Name == "" {
		return nil, fmt.Errorf("mapping spec is missing required 'name'")
	}
	// Guide is deliberately left empty when omitted: the caller's adapter
	// (or WithGuide option) supplies the effective guide, so a guideless
	// mapping validated through an eClaims adapter is not silently
	// validated as Core. An explicit guide in the mapping still wins.
	if spec.Resource == "" && spec.Profile == "" {
		return nil, fmt.Errorf("mapping %q must specify 'resource' or 'profile'", spec.Name)
	}
	if len(spec.Fields) == 0 && len(spec.Defaults) == 0 && strings.TrimSpace(spec.IDField) == "" {
		return nil, fmt.Errorf("mapping %q defines no fields; add at least one field mapping, a default, or an id_field", spec.Name)
	}
	for path := range spec.Defaults {
		segs, err := parsePath(path)
		if err != nil {
			return nil, err
		}
		// Defaults may set meta.* (checked against the profile canonical
		// at transform time); resourceType is always reserved.
		if len(segs) > 0 && segs[0].name == "resourceType" {
			return nil, fmt.Errorf("mapping %q default %q targets reserved element \"resourceType\"", spec.Name, path)
		}
	}
	type targetRef struct {
		field     string
		target    string
		segs      []pathSegment
		transform string
	}
	var allTargets []targetRef
	for fieldName, field := range spec.Fields {
		if strings.TrimSpace(fieldName) == "" {
			return nil, fmt.Errorf("mapping %q has a field with an empty name", spec.Name)
		}
		rules := field.Rules()
		if len(rules) == 0 {
			return nil, fmt.Errorf("mapping %q field %q specifies no target; use 'target' or 'targets'", spec.Name, fieldName)
		}
		seenTargets := make(map[string]bool, len(rules))
		for _, rule := range rules {
			segs, err := parsePath(rule.Target)
			if err != nil {
				return nil, err
			}
			if err := checkReservedTarget(spec.Name, fmt.Sprintf("field %q target %q", fieldName, rule.Target), segs); err != nil {
				return nil, err
			}
			if seenTargets[rule.Target] {
				return nil, fmt.Errorf("mapping %q field %q maps target %q more than once", spec.Name, fieldName, rule.Target)
			}
			seenTargets[rule.Target] = true
			allTargets = append(allTargets, targetRef{fieldName, rule.Target, segs, rule.Transform})
		}
	}
	// Two fields writing the same target (or one writing a prefix of
	// another's target) silently overwrite each other in field order.
	for i := 0; i < len(allTargets); i++ {
		for j := i + 1; j < len(allTargets); j++ {
			a, b := allTargets[i], allTargets[j]
			if a.target == b.target {
				return nil, fmt.Errorf("mapping %q fields %q and %q both map target %q", spec.Name, a.field, b.field, a.target)
			}
			// A prefix target whose transform produces a scalar would be
			// silently replaced by the longer target's object. Prefixes
			// producing objects (codeable_concept/coding/reference/
			// money_kes, or identity pass-through) merge legitimately and
			// are guarded at runtime by setPathValue instead.
			if (isPathPrefix(a.segs, b.segs) && producesScalar(a.transform)) || (isPathPrefix(b.segs, a.segs) && producesScalar(b.transform)) {
				return nil, fmt.Errorf("mapping %q fields %q (%q) and %q (%q) conflict: one target is a prefix of the other", spec.Name, a.field, a.target, b.field, b.target)
			}
		}
	}
	if err := ValidateTransforms(&spec); err != nil {
		return nil, err
	}
	return &spec, nil
}

// checkReservedTarget rejects targets that would overwrite the resourceType
// or meta.profile the engine itself emits.
func checkReservedTarget(mappingName, where string, segs []pathSegment) error {
	if len(segs) == 0 {
		return nil
	}
	switch segs[0].name {
	case "resourceType":
		return fmt.Errorf("mapping %q %s targets reserved element \"resourceType\"", mappingName, where)
	case "meta":
		return fmt.Errorf("mapping %q %s targets reserved element \"meta\" (the profile canonical is set by the engine)", mappingName, where)
	}
	return nil
}

// producesScalar reports whether a transform's output is a scalar value
// (as opposed to a FHIR object such as a CodeableConcept).
func producesScalar(transform string) bool {
	switch transform {
	case "lower", "upper", "trim", "date", "datetime", "kenya_phone", "split_name_given", "split_name_family":
		return true
	default:
		return false
	}
}

func isPathPrefix(prefix, full []pathSegment) bool {
	if len(prefix) >= len(full) {
		return false
	}
	for i := range prefix {
		if prefix[i] != full[i] {
			return false
		}
	}
	return true
}

// LoadMappingsDir loads all .yaml, .yml, and .json mapping files from a directory.
// Only regular files are read (symlinks, FIFOs and devices are rejected
// instead of followed or blocking), files are size-bounded, and two files
// declaring the same mapping name are an error instead of one silently
// overwriting the other.
func LoadMappingsDir(dir string) ([]*MappingSpec, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("reading mappings dir %q: %w", dir, err)
	}
	var specs []*MappingSpec
	byName := make(map[string]string)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if ext != ".yaml" && ext != ".yml" && ext != ".json" {
			continue
		}
		if !entry.Type().IsRegular() {
			return nil, fmt.Errorf("mapping file %q in %q is not a regular file", entry.Name(), dir)
		}
		raw, err := limits.ReadFileBounded(filepath.Join(dir, entry.Name()), limits.MaxConfigFileBytes)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		spec, err := ParseMapping(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		if prior, dup := byName[spec.Name]; dup {
			return nil, fmt.Errorf("duplicate mapping name %q in %s and %s", spec.Name, prior, entry.Name())
		}
		byName[spec.Name] = entry.Name()
		specs = append(specs, spec)
	}
	return specs, nil
}
