// Package routes defines built-in endpoint constants, importable predefined
// domain route packs for all six Kenya DHA Implementation Guides, YAML/JSON route
// pack parsing and validation, and typo-suggestion helpers so developers never
// misconfigure or mistype adapter HTTP routes.
package routes

import (
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/villefridus-ii-gitau/kenya-fhir/internal/limits"
	"github.com/villefridus-ii-gitau/kenya-fhir/internal/strictdecode"
	"github.com/villefridus-ii-gitau/kenya-fhir/internal/suggest"
	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
)

// Built-in HTTP route path constants exposed by the Kenya FHIR API server.
const (
	PathHealth       = "/health"
	PathGuides       = "/v1/guides"
	PathProfiles     = "/v1/profiles"
	PathMappings     = "/v1/mappings"
	PathRoutes       = "/v1/routes"
	PathRoutesImport = "/v1/routes/import"
	PathToFHIR       = "/v1/transform/to-fhir"
	PathFromFHIR     = "/v1/transform/from-fhir"
	PathValidate     = "/v1/validate"
	PathBundle       = "/v1/bundle"
	PathStructureMap = "/v1/structuremap"
	PathVerifyRun    = "/v1/verify/run"
	PathUI           = "/ui/"
)

// RouteMode identifies the execution behavior of an imported domain route.
type RouteMode string

const (
	ModeToFHIR   RouteMode = "to-fhir"
	ModeFromFHIR RouteMode = "from-fhir"
	ModeValidate RouteMode = "validate"
	ModeBundle   RouteMode = "bundle"
)

// RouteSpec defines a single predefined or user-imported HTTP route bound to a
// Kenya DHA Implementation Guide, profile, and mapping specification.
type RouteSpec struct {
	ID               string           `yaml:"id" json:"id"`
	Method           string           `yaml:"method" json:"method"`
	Path             string           `yaml:"path" json:"path"`
	Guide            profiles.GuideID `yaml:"guide" json:"guide"`
	Version          string           `yaml:"version,omitempty" json:"version,omitempty"`
	Profile          string           `yaml:"profile,omitempty" json:"profile,omitempty"`
	Mapping          string           `yaml:"mapping,omitempty" json:"mapping,omitempty"`
	Mode             RouteMode        `yaml:"mode" json:"mode"`
	SourceTable      string           `yaml:"source_table,omitempty" json:"source_table,omitempty"`
	ExpectedResource string           `yaml:"expected_resource,omitempty" json:"expected_resource,omitempty"`
	Strict           bool             `yaml:"strict,omitempty" json:"strict,omitempty"`
	Description      string           `yaml:"description,omitempty" json:"description,omitempty"`
}

// RoutePack groups related RouteSpecs under an optional mount prefix.
type RoutePack struct {
	Name        string      `yaml:"name" json:"name"`
	Prefix      string      `yaml:"prefix,omitempty" json:"prefix,omitempty"`
	Description string      `yaml:"description,omitempty" json:"description,omitempty"`
	Routes      []RouteSpec `yaml:"routes" json:"routes"`
}

// ParseRoutePack parses a RoutePack from YAML or JSON bytes.
func ParseRoutePack(data []byte) (*RoutePack, error) {
	trimmed := strings.TrimSpace(string(data))
	var pack RoutePack
	if strings.HasPrefix(trimmed, "{") {
		if err := strictdecode.JSON(data, &pack); err != nil {
			return nil, fmt.Errorf("parsing JSON route pack: %w", err)
		}
	} else {
		if err := strictdecode.YAML(data, &pack); err != nil {
			return nil, fmt.Errorf("parsing YAML route pack: %w", err)
		}
	}
	for i := range pack.Routes {
		if pack.Routes[i].Method == "" {
			pack.Routes[i].Method = http.MethodPost
		} else {
			pack.Routes[i].Method = strings.ToUpper(strings.TrimSpace(pack.Routes[i].Method))
		}
		pack.Routes[i].Mode = RouteMode(strings.ToLower(strings.TrimSpace(string(pack.Routes[i].Mode))))
		if pack.Routes[i].Mode == "" {
			pack.Routes[i].Mode = ModeToFHIR
		}
	}
	return &pack, nil
}

// LoadRoutePackFile loads and parses a YAML or JSON RoutePack from disk.
func LoadRoutePackFile(path string) (*RoutePack, error) {
	raw, err := limits.ReadFileBounded(path, limits.MaxConfigFileBytes)
	if err != nil {
		return nil, fmt.Errorf("reading route pack %q: %w", path, err)
	}
	return ParseRoutePack(raw)
}

// ValidatePack verifies that every RouteSpec in pack is well-formed, free of
// duplicate IDs or method+path collisions, and references valid DHA guides/profiles.
func ValidatePack(pack *RoutePack, reg *profiles.Registry) error {
	if pack == nil {
		return fmt.Errorf("route pack is nil")
	}
	if len(pack.Routes) == 0 {
		return fmt.Errorf("route pack %q contains no routes", pack.Name)
	}

	seenIDs := make(map[string]bool)
	seenPaths := make(map[string]bool)
	prefix := NormalizePrefix(pack.Prefix)

	for idx := range pack.Routes {
		r := &pack.Routes[idx]
		// Normalize in place so every later check (and the stored route)
		// sees the canonical spelling: an unnormalized mode previously
		// bypassed the mapping-required check below.
		r.ID = strings.TrimSpace(r.ID)
		r.Method = strings.ToUpper(strings.TrimSpace(r.Method))
		r.Mode = RouteMode(strings.ToLower(strings.TrimSpace(string(r.Mode))))
		r.Guide = profiles.GuideID(strings.TrimSpace(string(r.Guide)))
		if r.ID == "" {
			return fmt.Errorf("route[%d] is missing required 'id'", idx)
		}
		if seenIDs[r.ID] {
			return fmt.Errorf("duplicate route id %q in pack %q", r.ID, pack.Name)
		}
		seenIDs[r.ID] = true

		if !strings.HasPrefix(r.Path, "/") {
			return fmt.Errorf("route %q path %q must start with '/'", r.ID, r.Path)
		}
		method := r.Method
		if method != http.MethodGet && method != http.MethodPost && method != http.MethodPut {
			return fmt.Errorf("route %q has unsupported HTTP method %q (allowed: GET, POST, PUT)", r.ID, r.Method)
		}

		switch r.Mode {
		case ModeToFHIR, ModeFromFHIR, ModeValidate, ModeBundle:
		default:
			return fmt.Errorf("route %q has invalid mode %q (allowed: %s)%s", r.ID, r.Mode,
				strings.Join([]string{string(ModeToFHIR), string(ModeFromFHIR), string(ModeValidate), string(ModeBundle)}, ", "),
				suggest.Hint(string(r.Mode), []string{string(ModeToFHIR), string(ModeFromFHIR), string(ModeValidate), string(ModeBundle)}))
		}

		if (r.Mode == ModeToFHIR || r.Mode == ModeFromFHIR) && strings.TrimSpace(r.Mapping) == "" {
			return fmt.Errorf("route %q (mode=%s) requires a mapping name", r.ID, r.Mode)
		}

		fullPath := JoinPath(prefix, r.Path)
		if len(fullPath) > 256 || strings.ContainsAny(fullPath, "%?#\\\\") || path.Clean(fullPath) != fullPath {
			return fmt.Errorf("route %q requires a clean local path of at most 256 bytes", r.ID)
		}
		if _, err := url.ParseRequestURI(fullPath); err != nil {
			return fmt.Errorf("route %q has invalid path %q: %w", r.ID, fullPath, err)
		}
		for _, builtin := range BuiltinAdapterRoutes() {
			if fullPath == builtin.Path || fullPath == "/" || strings.HasPrefix(fullPath, PathUI) {
				return fmt.Errorf("route path %q is reserved", fullPath)
			}
		}
		key := method + " " + fullPath
		if seenPaths[key] {
			return fmt.Errorf("duplicate route method+path %q in pack %q", key, pack.Name)
		}
		seenPaths[key] = true

		if reg != nil {
			guide := r.Guide
			if guide != "" {
				desc, err := reg.ResolveGuide(string(guide))
				if err != nil {
					return fmt.Errorf("route %q: %w", r.ID, err)
				}
				guide = desc.ID
			}
			if r.Profile != "" {
				if guide != "" {
					if _, _, err := reg.ResolveProfile(guide, r.Version, r.Profile); err != nil {
						return fmt.Errorf("route %q: %w", r.ID, err)
					}
				} else {
					// A profile without a guide must still exist somewhere.
					found := false
					for _, g := range reg.ListGuides() {
						if _, _, err := reg.ResolveProfile(g.ID, r.Version, r.Profile); err == nil {
							found = true
							break
						}
					}
					if !found {
						candidates := make([]string, 0)
						seen := make(map[string]bool)
						for _, p := range reg.ListProfiles("") {
							for _, cand := range []string{p.ID, p.ResourceType} {
								if cand != "" && !seen[cand] {
									seen[cand] = true
									candidates = append(candidates, cand)
								}
							}
						}
						return fmt.Errorf("route %q: profile %q not found in any guide%s", r.ID, r.Profile, suggest.Hint(r.Profile, candidates))
					}
				}
			}
			if r.ExpectedResource != "" {
				if _, ok := reg.CanonicalResourceType(r.ExpectedResource); !ok {
					candidates := make([]string, 0)
					seen := make(map[string]bool)
					for _, p := range reg.ListProfiles("") {
						if p.ResourceType != "" && !seen[p.ResourceType] {
							seen[p.ResourceType] = true
							candidates = append(candidates, p.ResourceType)
						}
					}
					return fmt.Errorf("route %q: unknown expected_resource %q%s", r.ID, r.ExpectedResource, suggest.Hint(r.ExpectedResource, candidates))
				}
			}
		}
	}
	return nil
}

// NormalizePrefix normalizes an HTTP mount prefix (e.g. "api/fhir/" -> "/api/fhir", "/" -> "").
func NormalizePrefix(prefix string) string {
	p := strings.TrimSpace(prefix)
	if p == "" || p == "/" {
		return ""
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return strings.TrimRight(p, "/")
}

// JoinPath joins a normalized mount prefix with a route path.
func JoinPath(prefix, path string) string {
	np := NormalizePrefix(prefix)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	if np == "" {
		return path
	}
	return np + path
}

// SuggestClosestPath returns the closest candidate path to target using edit distance
// so 404 responses can guide callers who mistyped a predefined route.
func SuggestClosestPath(target string, candidates []string) string {
	return suggest.Closest(target, candidates)
}
