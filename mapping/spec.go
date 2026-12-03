package mapping

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/villefridus-ii-gitau/kenya-fhir/internal/jsonutil"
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

// Rules normalizes FieldMapping into a slice of TargetRule entries.
func (f FieldMapping) Rules() []TargetRule {
	if len(f.Targets) > 0 {
		return f.Targets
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

// ParseMapping parses a MappingSpec from YAML or JSON bytes.
func ParseMapping(data []byte) (*MappingSpec, error) {
	trimmed := strings.TrimSpace(string(data))
	var spec MappingSpec
	if strings.HasPrefix(trimmed, "{") {
		if err := jsonutil.Unmarshal(data, &spec); err != nil {
			return nil, fmt.Errorf("parsing JSON mapping: %w", err)
		}
	} else {
		if err := yaml.Unmarshal(data, &spec); err != nil {
			return nil, fmt.Errorf("parsing YAML mapping: %w", err)
		}
	}
	if spec.Name == "" {
		return nil, fmt.Errorf("mapping spec is missing required 'name'")
	}
	if spec.Guide == "" {
		spec.Guide = profiles.GuideCore
	}
	if spec.Resource == "" && spec.Profile == "" {
		return nil, fmt.Errorf("mapping %q must specify 'resource' or 'profile'", spec.Name)
	}
	for path := range spec.Defaults {
		if _, err := parsePath(path); err != nil {
			return nil, err
		}
	}
	for _, field := range spec.Fields {
		for _, rule := range field.Rules() {
			if _, err := parsePath(rule.Target); err != nil {
				return nil, err
			}
		}
	}
	if err := ValidateTransforms(&spec); err != nil {
		return nil, err
	}
	return &spec, nil
}

// LoadMappingsDir loads all .yaml, .yml, and .json mapping files from a directory.
func LoadMappingsDir(dir string) ([]*MappingSpec, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("reading mappings dir %q: %w", dir, err)
	}
	var specs []*MappingSpec
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if ext != ".yaml" && ext != ".yml" && ext != ".json" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		spec, err := ParseMapping(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		specs = append(specs, spec)
	}
	return specs, nil
}
