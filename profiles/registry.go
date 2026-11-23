package profiles

import (
	"fmt"
	"strings"
	"sync"
)

// GuideID identifies one of the six official Kenya DHA FHIR Implementation Guides.
type GuideID string

const (
	GuideCore    GuideID = "core"
	GuideEClaims GuideID = "eclaims"
	GuideKPS     GuideID = "kps"
	GuideERx     GuideID = "erx"
	GuideEMS     GuideID = "ems"
	GuideNCCP    GuideID = "nccp"
)

// PublicationStatus tracks the ImplementationGuide status field.
type PublicationStatus string

const (
	StatusActive PublicationStatus = "active"
	StatusDraft  PublicationStatus = "draft"
)

// BuildMaturity distinguishes CI/local IG builds from finalized production releases.
type BuildMaturity string

const (
	MaturityCIBuild BuildMaturity = "ci-local-build"
	MaturityRelease BuildMaturity = "release"
)

// GuideDescriptor captures metadata, publication status, and package coordinates for a DHA IG.
type GuideDescriptor struct {
	ID                GuideID           `json:"id"`
	PackageName       string            `json:"package_name"`
	Aliases           []string          `json:"aliases"`
	Title             string            `json:"title"`
	Version           string            `json:"version"`
	FHIRVersion       string            `json:"fhir_version"`
	Status            PublicationStatus `json:"status"`
	BuildMaturity     BuildMaturity     `json:"build_maturity"`
	NotForPublication bool              `json:"not_for_publication"`
	ManifestURLField  string            `json:"manifest_url_field"`
	CanonicalURL      string            `json:"canonical_url"`
	DownloadURL       string            `json:"download_url"`
	SHA256            string            `json:"sha256"`
	Dependencies      map[string]string `json:"dependencies"`
	Jurisdiction      string            `json:"jurisdiction"`
	ExpectedMismatches int              `json:"expected_upstream_mismatches"`
}

// SliceDefinition describes a named FHIR slice such as Patient.identifier:shaNumber.
type SliceDefinition struct {
	Name              string `json:"name"`
	DiscriminatorPath string `json:"discriminator_path"`
	FixedSystem       string `json:"fixed_system"`
	ExtensionURL      string `json:"extension_url,omitempty"`
	Min               int    `json:"min"`
	Max               string `json:"max"`
}

// ElementConstraint captures cardinality, types, bindings, and slices for a FHIR element path.
type ElementConstraint struct {
	Path            string                     `json:"path"`
	Min             int                        `json:"min"`
	Max             string                     `json:"max"`
	Types           []string                   `json:"types,omitempty"`
	MustSupport     bool                       `json:"must_support,omitempty"`
	BindingValueSet string                     `json:"binding_value_set,omitempty"`
	BindingStrength string                     `json:"binding_strength,omitempty"`
	FixedURI        string                     `json:"fixed_uri,omitempty"`
	FixedCode       string                     `json:"fixed_code,omitempty"`
	Slices          map[string]SliceDefinition `json:"slices,omitempty"`
}

// ProfileDefinition describes a FHIR R4 StructureDefinition from a Kenya DHA guide.
type ProfileDefinition struct {
	ID             string                                `json:"id"`
	Guide          GuideID                               `json:"guide"`
	Version        string                                `json:"version"`
	ResourceType   string                                `json:"resource_type"`
	CanonicalURL   string                                `json:"canonical_url"`
	Title          string                                `json:"title"`
	Kind           string                                `json:"kind"`
	BaseDefinition string                                `json:"base_definition"`
	Elements       map[string]ElementConstraint          `json:"elements"`
	Slices         map[string]map[string]SliceDefinition `json:"slices,omitempty"`
	Extensions     map[string]string                     `json:"extensions,omitempty"`
}

// UpstreamIssue records upstream DHA IG anomalies (CI flags, canonical mismatches, alias drift)
// detected without quietly modifying official definitions.
type UpstreamIssue struct {
	Guide                   GuideID `json:"guide"`
	PackageName             string  `json:"package_name"`
	ResourceType            string  `json:"resource_type,omitempty"`
	ResourceID              string  `json:"resource_id,omitempty"`
	ResourceURL             string  `json:"resource_url,omitempty"`
	ExpectedCanonicalPrefix string  `json:"expected_canonical_prefix,omitempty"`
	IssueType               string  `json:"issue_type"`
	Message                 string  `json:"message"`
}

// Registry stores all loaded DHA Implementation Guides and their StructureDefinitions.
type Registry struct {
	mu       sync.RWMutex
	guides   map[GuideID]*GuideDescriptor
	aliases  map[string]GuideID
	profiles map[string]*ProfileDefinition // key: canonicalURL
	byGuide  map[GuideID]map[string]*ProfileDefinition
	issues   map[GuideID][]UpstreamIssue
}

// NewRegistry returns a Registry preloaded with verified definitions for all six DHA IGs.
func NewRegistry() *Registry {
	r := &Registry{
		guides:   make(map[GuideID]*GuideDescriptor),
		aliases:  make(map[string]GuideID),
		profiles: make(map[string]*ProfileDefinition),
		byGuide:  make(map[GuideID]map[string]*ProfileDefinition),
		issues:   make(map[GuideID][]UpstreamIssue),
	}
	loadEmbedded(r)
	return r
}

// RegisterGuide adds or updates a GuideDescriptor and indexes its package name and aliases.
func (r *Registry) RegisterGuide(g *GuideDescriptor) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *g
	r.guides[g.ID] = &cp
	r.aliases[strings.ToLower(string(g.ID))] = g.ID
	if g.PackageName != "" {
		r.aliases[strings.ToLower(g.PackageName)] = g.ID
	}
	for _, a := range g.Aliases {
		r.aliases[strings.ToLower(a)] = g.ID
	}
	if _, ok := r.byGuide[g.ID]; !ok {
		r.byGuide[g.ID] = make(map[string]*ProfileDefinition)
	}
}

// RegisterProfile adds or replaces a ProfileDefinition in the registry.
func (r *Registry) RegisterProfile(p *ProfileDefinition) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.byGuide[p.Guide]; !ok {
		r.byGuide[p.Guide] = make(map[string]*ProfileDefinition)
	}
	r.profiles[p.CanonicalURL] = p
	r.byGuide[p.Guide][strings.ToLower(p.ID)] = p
}

// RecordIssues stores upstream audit findings for a guide.
func (r *Registry) RecordIssues(guide GuideID, issues []UpstreamIssue) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.issues[guide] = append([]UpstreamIssue(nil), issues...)
}

// IssuesForGuide returns recorded upstream audit findings for the specified guide.
func (r *Registry) IssuesForGuide(guide GuideID) []UpstreamIssue {
	r.mu.RLock()
	defer r.mu.RUnlock()
	list := r.issues[guide]
	out := make([]UpstreamIssue, len(list))
	copy(out, list)
	return out
}

// ResolveGuide resolves a guide identifier, package name, or alias (e.g. "fhir.kenyaClaimsIG" -> "eclaims").
func (r *Registry) ResolveGuide(nameOrAlias string) (*GuideDescriptor, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	gid, ok := r.aliases[strings.ToLower(strings.TrimSpace(nameOrAlias))]
	if !ok {
		return nil, fmt.Errorf("unknown Kenya DHA implementation guide %q", nameOrAlias)
	}
	g, ok := r.guides[gid]
	if !ok {
		return nil, fmt.Errorf("guide %q is not loaded", gid)
	}
	cp := *g
	return &cp, nil
}

// ListGuides returns all registered DHA Implementation Guides in canonical module order.
func (r *Registry) ListGuides() []*GuideDescriptor {
	r.mu.RLock()
	defer r.mu.RUnlock()
	order := []GuideID{GuideCore, GuideEClaims, GuideKPS, GuideERx, GuideEMS, GuideNCCP}
	out := make([]*GuideDescriptor, 0, len(r.guides))
	seen := make(map[GuideID]bool)
	for _, id := range order {
		if g, ok := r.guides[id]; ok {
			cp := *g
			out = append(out, &cp)
			seen[id] = true
		}
	}
	for id, g := range r.guides {
		if !seen[id] {
			cp := *g
			out = append(out, &cp)
		}
	}
	return out
}

// ListProfiles returns all profiles belonging to the specified guide (or all guides if guide == "").
func (r *Registry) ListProfiles(guide GuideID) []*ProfileDefinition {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []*ProfileDefinition
	if guide == "" {
		for _, p := range r.profiles {
			out = append(out, p)
		}
		return out
	}
	gid, ok := r.aliases[strings.ToLower(string(guide))]
	if !ok {
		gid = guide
	}
	for _, p := range r.byGuide[gid] {
		out = append(out, p)
	}
	return out
}

// ResolveProfile resolves a profile by ID, canonical URL, or FHIR resourceType within a guide and optional version.
func (r *Registry) ResolveProfile(guide GuideID, version string, profileOrResource string) (*ProfileDefinition, *GuideDescriptor, error) {
	g, err := r.ResolveGuide(string(guide))
	if err != nil {
		return nil, nil, err
	}
	if version != "" && g.Version != "" && version != g.Version {
		return nil, g, fmt.Errorf("guide %q requested version %q, but loaded version is %q", g.ID, version, g.Version)
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	key := strings.TrimSpace(profileOrResource)
	if key == "" {
		return nil, g, fmt.Errorf("profile or resource type is required for guide %q", g.ID)
	}
	// 1. Exact canonical URL match
	if p, ok := r.profiles[key]; ok {
		if p.Guide == g.ID || guide == "" {
			return p, g, nil
		}
	}
	// 2. Profile ID match in guide
	if p, ok := r.byGuide[g.ID][strings.ToLower(key)]; ok {
		return p, g, nil
	}
	// 3. Fallback: match by FHIR resourceType when unique or canonical default exists
	var matches []*ProfileDefinition
	for _, p := range r.byGuide[g.ID] {
		if strings.EqualFold(p.ResourceType, key) && p.Kind == "resource" {
			matches = append(matches, p)
		}
	}
	if len(matches) == 1 {
		return matches[0], g, nil
	}
	if len(matches) > 1 {
		// Prefer shortest/base profile ID such as "kenya-core-patient", "ke-eclaims-claim", etc.
		best := matches[0]
		for _, m := range matches[1:] {
			if len(m.ID) < len(best.ID) {
				best = m
			}
		}
		return best, g, nil
	}
	return nil, g, fmt.Errorf("profile %q not found in guide %q (v%s)", profileOrResource, g.ID, g.Version)
}
