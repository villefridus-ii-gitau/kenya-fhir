package profiles

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/villefridus-ii-gitau/kenya-fhir/internal/suggest"
)

// GuideID identifies one of the six official Kenya DHA FHIR Implementation Guides.
type GuideID string

// NormalizeVersion canonicalizes a user-supplied guide version so that the
// common spellings "1.0.0", "v1.0.0" and " 1.0.0 " all compare equal to the
// installed version. It deliberately does not invent missing components:
// "1.0" stays "1.0" and still mismatches a "1.0.0" guide.
func NormalizeVersion(version string) string {
	v := strings.TrimSpace(version)
	if len(v) > 0 && (v[0] == 'v' || v[0] == 'V') {
		v = strings.TrimSpace(v[1:])
	}
	return v
}

// CanonicalResourceType returns the correctly-cased FHIR resource type for a
// case-insensitive name (for example "patient" -> "Patient"), searching every
// registered guide's profiles. The second result is false when no registered
// profile uses that resource type.
func (r *Registry) CanonicalResourceType(name string) (string, bool) {
	if r == nil {
		return "", false
	}
	key := strings.TrimSpace(name)
	if key == "" {
		return "", false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, byID := range r.byGuide {
		for _, p := range byID {
			if p != nil && p.ResourceType != "" && strings.EqualFold(p.ResourceType, key) {
				return p.ResourceType, true
			}
		}
	}
	return "", false
}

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
	ID                 GuideID           `json:"id"`
	PackageName        string            `json:"package_name"`
	Aliases            []string          `json:"aliases"`
	Title              string            `json:"title"`
	Version            string            `json:"version"`
	FHIRVersion        string            `json:"fhir_version"`
	Status             PublicationStatus `json:"status"`
	BuildMaturity      BuildMaturity     `json:"build_maturity"`
	NotForPublication  bool              `json:"not_for_publication"`
	ManifestURLField   string            `json:"manifest_url_field"`
	CanonicalURL       string            `json:"canonical_url"`
	DownloadURL        string            `json:"download_url"`
	SHA256             string            `json:"sha256"`
	Dependencies       map[string]string `json:"dependencies"`
	Jurisdiction       string            `json:"jurisdiction"`
	ExpectedMismatches int               `json:"expected_upstream_mismatches"`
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
	Path              string                     `json:"path"`
	Min               int                        `json:"min"`
	Max               string                     `json:"max"`
	Types             []string                   `json:"types,omitempty"`
	MustSupport       bool                       `json:"must_support,omitempty"`
	BindingValueSet   string                     `json:"binding_value_set,omitempty"`
	BindingStrength   string                     `json:"binding_strength,omitempty"`
	FixedURI          string                     `json:"fixed_uri,omitempty"`
	DeclaredCanonical string                     `json:"declared_canonical,omitempty"`
	FixedCode         string                     `json:"fixed_code,omitempty"`
	Slices            map[string]SliceDefinition `json:"slices,omitempty"`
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

type canonicalKey struct {
	guide GuideID
	url   string
}

// ErrAmbiguousProfile means the guide has several profiles for this resource type.
var ErrAmbiguousProfile = errors.New("multiple profiles apply; specify a profile ID or canonical URL")

// Registry stores all loaded DHA Implementation Guides and their StructureDefinitions.
type Registry struct {
	mu       sync.RWMutex
	guides   map[GuideID]*GuideDescriptor
	aliases  map[string]GuideID
	profiles map[canonicalKey]*ProfileDefinition
	byGuide  map[GuideID]map[string]*ProfileDefinition
	archives map[GuideID]*Archive
	issues   map[GuideID][]UpstreamIssue
}

// NewRegistry returns a Registry preloaded with verified definitions for all six DHA IGs.
func NewRegistry() *Registry {
	base := publishedRegistry()
	r := emptyRegistry()
	r.guides = maps.Clone(base.guides)
	r.aliases = maps.Clone(base.aliases)
	r.profiles = maps.Clone(base.profiles)
	r.issues = maps.Clone(base.issues)
	r.archives = maps.Clone(base.archives)
	for id, definitions := range base.byGuide {
		r.byGuide[id] = maps.Clone(definitions)
	}
	return r
}

func emptyRegistry() *Registry {
	return &Registry{
		archives: make(map[GuideID]*Archive),
		guides:   make(map[GuideID]*GuideDescriptor),
		aliases:  make(map[string]GuideID),
		profiles: make(map[canonicalKey]*ProfileDefinition),
		byGuide:  make(map[GuideID]map[string]*ProfileDefinition),
		issues:   make(map[GuideID][]UpstreamIssue),
	}
}

// RegisterGuide adds or updates a GuideDescriptor and indexes its package name and aliases.
func (r *Registry) RegisterGuide(g *GuideDescriptor) {
	if r == nil || g == nil {
		return // Ignore a nil descriptor instead of panicking on g.ID.
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureMaps()
	r.registerGuide(g)
}

// ensureMaps makes the zero value of Registry usable. NewRegistry is still the
// supported constructor, but defensive initialization avoids a nil-map panic
// when a caller builds the struct directly. The caller must hold the lock.
func (r *Registry) ensureMaps() {
	if r.archives == nil {
		r.archives = make(map[GuideID]*Archive)
	}
	if r.guides == nil {
		r.guides = make(map[GuideID]*GuideDescriptor)
	}
	if r.aliases == nil {
		r.aliases = make(map[string]GuideID)
	}
	if r.profiles == nil {
		r.profiles = make(map[canonicalKey]*ProfileDefinition)
	}
	if r.byGuide == nil {
		r.byGuide = make(map[GuideID]map[string]*ProfileDefinition)
	}
	if r.issues == nil {
		r.issues = make(map[GuideID][]UpstreamIssue)
	}
}

func (r *Registry) registerGuide(g *GuideDescriptor) {
	if strings.TrimSpace(string(g.ID)) == "" {
		return // A guide without an ID would register the empty alias.
	}
	if r.guides[g.ID] != nil {
		for alias, id := range r.aliases {
			if id == g.ID {
				delete(r.aliases, alias)
			}
		}
	}
	r.guides[g.ID] = cloneGuide(g)
	// Register aliases without letting one guide hijack another guide's
	// name: the first registration wins, later claimants are ignored.
	setAlias := func(name string) {
		key := strings.ToLower(strings.TrimSpace(name))
		if key == "" {
			return
		}
		if existing, ok := r.aliases[key]; ok && existing != g.ID {
			return
		}
		r.aliases[key] = g.ID
	}
	setAlias(string(g.ID))
	if g.PackageName != "" {
		setAlias(g.PackageName)
	}
	for _, a := range g.Aliases {
		setAlias(a)
	}
	if _, ok := r.byGuide[g.ID]; !ok {
		r.byGuide[g.ID] = make(map[string]*ProfileDefinition)
	}
}

// RegisterProfile adds or replaces a ProfileDefinition in the registry.
func (r *Registry) RegisterProfile(p *ProfileDefinition) {
	if r == nil || p == nil {
		return // Ignore a nil profile instead of panicking on p.Guide.
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureMaps()
	r.registerProfile(cloneProfile(p))
}

func (r *Registry) registerProfile(p *ProfileDefinition) {
	if _, ok := r.byGuide[p.Guide]; !ok {
		r.byGuide[p.Guide] = make(map[string]*ProfileDefinition)
	}
	key := strings.ToLower(p.ID)
	if old := r.byGuide[p.Guide][key]; old != nil {
		delete(r.profiles, canonicalKey{p.Guide, old.CanonicalURL})
	}
	r.profiles[canonicalKey{p.Guide, p.CanonicalURL}] = p
	r.byGuide[p.Guide][key] = p
}

// RecordIssues stores upstream audit findings for a guide.
func (r *Registry) RecordIssues(guide GuideID, issues []UpstreamIssue) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureMaps()
	r.issues[guide] = append([]UpstreamIssue(nil), issues...)
}

// IssuesForGuide returns recorded upstream audit findings for the specified guide.
func (r *Registry) IssuesForGuide(guide GuideID) []UpstreamIssue {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	list := r.issues[guide]
	out := make([]UpstreamIssue, len(list))
	copy(out, list)
	return out
}

// ResolveGuide resolves a guide identifier, package name, or alias (e.g. "fhir.kenyaClaimsIG" -> "eclaims").
func (r *Registry) ResolveGuide(nameOrAlias string) (*GuideDescriptor, error) {
	if r == nil {
		return nil, fmt.Errorf("profile registry is not initialized; use NewRegistry")
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	g, err := r.resolveGuide(nameOrAlias)
	if err != nil {
		return nil, err
	}
	return cloneGuide(g), nil
}

func (r *Registry) resolveGuide(nameOrAlias string) (*GuideDescriptor, error) {
	gid, ok := r.aliases[strings.ToLower(strings.TrimSpace(nameOrAlias))]
	if !ok {
		return nil, fmt.Errorf("unknown Kenya DHA implementation guide %q%s", nameOrAlias, r.guideHint(nameOrAlias))
	}
	g, ok := r.guides[gid]
	if !ok {
		return nil, fmt.Errorf("guide %q is not loaded", gid)
	}
	return g, nil
}

// guideHint builds a "did you mean" suffix from every registered id, package
// name and alias. The caller must hold the registry lock.
func (r *Registry) guideHint(name string) string {
	candidates := make([]string, 0, len(r.aliases)+len(r.guides))
	for alias := range r.aliases {
		candidates = append(candidates, alias)
	}
	for id := range r.guides {
		candidates = append(candidates, string(id))
	}
	return suggest.Hint(name, candidates)
}

// ListGuides returns all registered DHA Implementation Guides in canonical module order.
func (r *Registry) ListGuides() []*GuideDescriptor {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	order := []GuideID{GuideCore, GuideEClaims, GuideKPS, GuideERx, GuideEMS, GuideNCCP}
	out := make([]*GuideDescriptor, 0, len(r.guides))
	seen := make(map[GuideID]bool)
	for _, id := range order {
		if g, ok := r.guides[id]; ok {
			out = append(out, cloneGuide(g))
			seen[id] = true
		}
	}
	for id, g := range r.guides {
		if !seen[id] {
			out = append(out, cloneGuide(g))
		}
	}
	return out
}

// ListProfiles returns all profiles belonging to the specified guide (or all guides if guide == "").
func (r *Registry) ListProfiles(guide GuideID) []*ProfileDefinition {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []*ProfileDefinition
	if guide == "" {
		for _, p := range r.profiles {
			out = append(out, cloneProfile(p))
		}
		return out
	}
	gid, ok := r.aliases[strings.ToLower(strings.TrimSpace(string(guide)))]
	if !ok {
		gid = guide
	}
	for _, p := range r.byGuide[gid] {
		out = append(out, cloneProfile(p))
	}
	return out
}

// ResolveProfile resolves a profile by ID, canonical URL, or FHIR resourceType within a guide and optional version.
func (r *Registry) ResolveProfile(guide GuideID, version string, profileOrResource string) (*ProfileDefinition, *GuideDescriptor, error) {
	if r == nil {
		return nil, nil, fmt.Errorf("profile registry is not initialized; use NewRegistry")
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	g, err := r.resolveGuide(string(guide))
	if err != nil {
		return nil, nil, err
	}
	p, err := r.resolveProfile(g, version, profileOrResource)
	if err != nil {
		return nil, cloneGuide(g), err
	}
	return cloneProfile(p), cloneGuide(g), nil
}

// MappingProfile is a read-only view of the profile data needed for mapping.
// A registry update leaves existing views valid for their original revision.
type MappingProfile struct {
	definition *ProfileDefinition
}

// ResolveMappingProfile resolves a mapping's profile without copying its element tree.
func (r *Registry) ResolveMappingProfile(guide GuideID, version, hint string) (MappingProfile, error) {
	if r == nil {
		return MappingProfile{}, fmt.Errorf("profile registry is not initialized; use NewRegistry")
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	g, err := r.resolveGuide(string(guide))
	if err != nil {
		return MappingProfile{}, err
	}
	p, err := r.resolveProfile(g, version, hint)
	return MappingProfile{definition: p}, err
}

// Identity returns the profile's identifying fields or an empty identity.
func (p MappingProfile) Identity() ProfileIdentity {
	if p.definition == nil {
		return ProfileIdentity{}
	}
	d := p.definition
	return ProfileIdentity{d.ID, d.CanonicalURL, d.Version, d.ResourceType}
}

// DeclaredCanonical returns a fixed canonical declared at an element path.
func (p MappingProfile) DeclaredCanonical(path string) string {
	if p.definition == nil {
		return ""
	}
	return p.definition.Elements[path].DeclaredCanonical
}

// Slice returns the slice constraint at the element path, if present.
func (p MappingProfile) Slice(path, name string) SliceDefinition {
	if p.definition == nil {
		return SliceDefinition{}
	}
	return p.definition.Slices[path][name]
}

// ExtensionURL returns the canonical URL registered for an extension slice.
func (p MappingProfile) ExtensionURL(name string) string {
	if p.definition == nil {
		return ""
	}
	return p.definition.Extensions[name]
}

// ProfileIdentity identifies a published StructureDefinition without copying its element tree.
type ProfileIdentity struct{ ID, CanonicalURL, Version, ResourceType string }

// ValidationTarget selects metadata, archive and profile from the same installed revision.
// An empty hint selects the guide and archive for base Bundle validation.
func (r *Registry) ValidationTarget(guide GuideID, version, hint string) (*GuideDescriptor, *Archive, ProfileIdentity, error) {
	if r == nil {
		return nil, nil, ProfileIdentity{}, fmt.Errorf("profile registry is not initialized; use NewRegistry")
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	var profile ProfileIdentity
	g, err := r.resolveGuide(string(guide))
	if err != nil {
		return nil, nil, profile, err
	}
	desc := cloneGuide(g)
	if version != "" && NormalizeVersion(version) != g.Version {
		return desc, nil, profile, fmt.Errorf("guide %q has version %q, requested %q", g.ID, g.Version, version)
	}
	if hint != "" {
		p, err := r.resolveProfile(g, version, hint)
		if err != nil {
			return desc, nil, profile, err
		}
		profile = ProfileIdentity{p.ID, p.CanonicalURL, p.Version, p.ResourceType}
	}
	return desc, r.archives[g.ID], profile, nil
}

// HasProfileCanonical reports whether canonical identifies an installed
// resource profile of this type in the selected guide. Versioned canonicals
// must match the installed profile version.
func (r *Registry) HasProfileCanonical(guide GuideID, resourceType, canonical string) bool {
	if r == nil {
		return false
	}
	url, version, versioned := strings.Cut(canonical, "|")
	r.mu.RLock()
	defer r.mu.RUnlock()
	if gid, ok := r.aliases[strings.ToLower(strings.TrimSpace(string(guide)))]; ok {
		guide = gid
	}
	p := r.profiles[canonicalKey{guide, url}]
	return p != nil && p.Kind == "resource" && strings.EqualFold(p.ResourceType, resourceType) && (!versioned || NormalizeVersion(version) == p.Version)
}

// The caller holds the registry's read lock.
func (r *Registry) resolveProfile(g *GuideDescriptor, version, hint string) (*ProfileDefinition, error) {
	if version != "" && NormalizeVersion(version) != g.Version {
		return nil, fmt.Errorf("guide %q has version %q, requested %q", g.ID, g.Version, version)
	}
	key := strings.TrimSpace(hint)
	if key == "" {
		return nil, fmt.Errorf("profile or resource type is required for guide %q", g.ID)
	}
	canonical, requestedVersion, versioned := strings.Cut(key, "|")
	if p := r.profiles[canonicalKey{g.ID, canonical}]; p != nil {
		if versioned && NormalizeVersion(requestedVersion) != p.Version {
			return nil, fmt.Errorf("profile %q has version %q", canonical, p.Version)
		}
		return p, nil
	}
	if p := r.byGuide[g.ID][strings.ToLower(key)]; p != nil {
		return p, nil
	}
	var found *ProfileDefinition
	for _, p := range r.byGuide[g.ID] {
		if p.Kind != "resource" || !strings.EqualFold(p.ResourceType, key) {
			continue
		}
		if found != nil {
			return nil, fmt.Errorf("%s %s: %w", g.ID, key, ErrAmbiguousProfile)
		}
		found = p
	}
	if found != nil {
		return found, nil
	}
	candidates := make([]string, 0, len(r.byGuide[g.ID])*2)
	for key := range r.byGuide[g.ID] {
		candidates = append(candidates, key)
	}
	for _, p := range r.byGuide[g.ID] {
		if p.ResourceType != "" {
			candidates = append(candidates, p.ResourceType)
		}
	}
	return nil, fmt.Errorf("profile %q not found in guide %q (v%s)%s",
		hint, g.ID, g.Version, suggest.Hint(hint, candidates))
}

func cloneGuide(g *GuideDescriptor) *GuideDescriptor {
	c := *g
	c.Dependencies = maps.Clone(g.Dependencies)
	c.Aliases = slices.Clone(g.Aliases)
	return &c
}

func cloneProfile(p *ProfileDefinition) *ProfileDefinition {
	c := *p
	c.Elements = maps.Clone(p.Elements)
	for path, element := range c.Elements {
		element.Types = slices.Clone(element.Types)
		element.Slices = maps.Clone(element.Slices)
		c.Elements[path] = element
	}
	c.Extensions = maps.Clone(p.Extensions)
	c.Slices = maps.Clone(p.Slices)
	for path, v := range c.Slices {
		c.Slices[path] = maps.Clone(v)
	}
	return &c
}

// Archive contains the immutable package used to build a guide's catalog.
type Archive struct {
	data     []byte
	embedded bool
}

// Embedded reports whether the archive was shipped with the SDK.
func (a *Archive) Embedded() bool { return a != nil && a.embedded }

// Bytes returns a copy suitable for loading into a FHIR validator.
func (a *Archive) Bytes() []byte {
	if a == nil {
		return nil
	}
	return slices.Clone(a.data)
}

// Archive returns the installed package for a guide, or nil for a metadata-only guide.
func (r *Registry) Archive(id GuideID) *Archive {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if gid, ok := r.aliases[strings.ToLower(strings.TrimSpace(string(id)))]; ok {
		id = gid
	}
	return r.archives[id]
}
