package mapping

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/villefridus-ii-gitau/kenya-fhir/internal/limits"
	"github.com/villefridus-ii-gitau/kenya-fhir/internal/suggest"
	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
	"github.com/villefridus-ii-gitau/kenya-fhir/terminology"
)

// knownTransforms is the complete set of forward transform names accepted in
// mapping specs. Validating them at parse time turns a typo such as
// "transfrom: lower" (silently ignored before) into an actionable error.
var knownTransforms = []string{
	"", "identity", "date", "datetime", "lower", "upper", "trim",
	"split_name_given", "split_name_family", "kenya_phone", "reference",
	"codeable_concept", "coding", "money_kes",
}

// Engine executes declarative bidirectional mappings between application records and FHIR R4 resources.
type Engine struct {
	mu          sync.RWMutex
	profiles    *profiles.Registry
	terminology *terminology.Registry
	specs       map[string]*MappingSpec
	// guide is the fallback for specs that omit their own guide. Adapters
	// set it to their configured guide; when unset it defaults to core.
	guide profiles.GuideID
}

// SetDefaultGuide sets the guide used for specs that do not declare one.
func (e *Engine) SetDefaultGuide(guide profiles.GuideID) {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.guide = guide
}

// NewEngine creates a mapping Engine backed by profile and terminology registries.
func NewEngine(profReg *profiles.Registry, termReg *terminology.Registry) *Engine {
	if profReg == nil {
		profReg = profiles.NewRegistry()
	}
	if termReg == nil {
		termReg = terminology.NewRegistry()
	}
	return &Engine{
		profiles:    profReg,
		terminology: termReg,
		specs:       make(map[string]*MappingSpec),
	}
}

// RegisterSpec registers a parsed MappingSpec by its Name. A nil spec is
// ignored rather than causing a nil-pointer panic in long-running services.
func (e *Engine) RegisterSpec(spec *MappingSpec) {
	if e == nil || spec == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.specs == nil {
		e.specs = make(map[string]*MappingSpec)
	}
	e.specs[spec.Name] = cloneSpec(spec)
}

// ensureRegistries makes the zero value of Engine usable. NewEngine is still
// the supported constructor; this avoids nil-pointer panics for direct struct
// literals. The caller must hold the write lock.
func (e *Engine) ensureRegistries() {
	if e.profiles == nil {
		e.profiles = profiles.NewRegistry()
	}
	if e.terminology == nil {
		e.terminology = terminology.NewRegistry()
	}
	if e.specs == nil {
		e.specs = make(map[string]*MappingSpec)
	}
}

// GetSpec retrieves a registered MappingSpec by name.
func (e *Engine) GetSpec(name string) (*MappingSpec, bool) {
	if e == nil {
		return nil, false
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	s, ok := e.specs[name]
	if !ok {
		return nil, false
	}
	return cloneSpec(s), true
}

// ListSpecs returns all registered MappingSpecs.
func (e *Engine) ListSpecs() []*MappingSpec {
	if e == nil {
		return nil
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]*MappingSpec, 0, len(e.specs))
	for _, s := range e.specs {
		out = append(out, cloneSpec(s))
	}
	return out
}

// LoadDir reads all mapping files in dir and registers them.
func (e *Engine) LoadDir(dir string) error {
	if e == nil {
		return fmt.Errorf("mapping engine is not initialized; use NewEngine")
	}
	specs, err := LoadMappingsDir(dir)
	if err != nil {
		return err
	}
	for _, s := range specs {
		e.RegisterSpec(s)
	}
	return nil
}

// ValidateTransforms rejects unknown transform names in a mapping spec. It is
// called by ParseMapping so typos are reported when the mapping is loaded, not
// much later during a patient transformation.
func ValidateTransforms(spec *MappingSpec) error {
	if spec == nil {
		return fmt.Errorf("mapping spec is nil")
	}
	for _, field := range spec.Fields {
		for _, rule := range field.Rules() {
			valid := false
			for _, known := range knownTransforms {
				if rule.Transform == known {
					valid = true
					break
				}
			}
			if !valid {
				return fmt.Errorf("unknown transform %q for target %q%s",
					rule.Transform, rule.Target, suggest.Hint(rule.Transform, knownTransforms))
			}
		}
	}
	return nil
}

// MissingMappingError builds the error returned for an unregistered mapping,
// including a "did you mean" hint when the name is a likely typo.
func MissingMappingError(name string, registered []string) error {
	slices.Sort(registered)
	return fmt.Errorf("mapping %q is not registered%s", name, suggest.Hint(name, registered))
}

// Names returns a snapshot of the registered mapping names.
func (e *Engine) Names() []string {
	if e == nil {
		return nil
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]string, 0, len(e.specs))
	for name := range e.specs {
		out = append(out, name)
	}
	return out
}

func (e *Engine) resolveProfile(spec *MappingSpec) (profiles.MappingProfile, error) {
	if e == nil {
		return profiles.MappingProfile{}, fmt.Errorf("mapping engine is not initialized; use NewEngine")
	}
	e.mu.Lock()
	e.ensureRegistries()
	e.mu.Unlock()
	guide := spec.Guide
	if strings.TrimSpace(string(guide)) == "" {
		guide = e.guide
	}
	if strings.TrimSpace(string(guide)) == "" {
		guide = profiles.GuideCore
	}
	profileTarget := spec.Profile
	if profileTarget == "" {
		profileTarget = spec.Resource
	}
	prof, err := e.profiles.ResolveMappingProfile(guide, spec.Version, profileTarget)
	if err == nil || spec.Profile != "" || spec.Resource == "" || errors.Is(err, profiles.ErrAmbiguousProfile) {
		return prof, err
	}
	// A resource-only mapping can run without profile metadata when its installed guide has no matching profile.
	desc, guideErr := e.profiles.ResolveGuide(string(guide))
	if guideErr != nil || (spec.Version != "" && profiles.NormalizeVersion(spec.Version) != desc.Version) {
		return prof, err
	}
	return prof, nil
}

// ToFHIR transforms an application data map into a FHIR R4 resource map according to mappingName.
func (e *Engine) ToFHIR(mappingName string, source map[string]any) (map[string]any, error) {
	if e == nil {
		return nil, fmt.Errorf("mapping engine is not initialized; use NewEngine")
	}
	e.mu.RLock()
	spec, ok := e.specs[mappingName]
	e.mu.RUnlock()
	if !ok {
		return nil, MissingMappingError(mappingName, e.Names())
	}

	return e.Transform(spec, source)
}

// Transform applies a particular mapping so callers can validate against that same revision.
func (e *Engine) Transform(spec *MappingSpec, source map[string]any) (map[string]any, error) {
	if spec == nil {
		return nil, fmt.Errorf("mapping spec is nil")
	}
	prof, err := e.resolveProfile(spec)
	if err != nil {
		return nil, err
	}

	identity := prof.Identity()
	resType := strings.TrimSpace(spec.Resource)
	if identity.ResourceType != "" {
		if resType != "" && !strings.EqualFold(resType, identity.ResourceType) {
			return nil, fmt.Errorf("mapping %q declares resource %q but profile %q is for %q", spec.Name, spec.Resource, identity.ID, identity.ResourceType)
		}
		// The profile's spelling is canonical: "patient" must not be
		// emitted as resourceType "patient".
		resType = identity.ResourceType
	} else if canonical, ok := e.profiles.CanonicalResourceType(resType); ok {
		resType = canonical
	}
	out := map[string]any{
		"resourceType": resType,
	}
	effectiveCanonical := identity.CanonicalURL
	if effectiveCanonical != "" {
		if fixed := prof.DeclaredCanonical(resType + ".meta.profile"); fixed != "" {
			effectiveCanonical = fixed
		}
		out["meta"] = map[string]any{
			"profile": []any{effectiveCanonical},
		}
	}

	if err := validateTargetSlices(spec, prof, resType); err != nil {
		return nil, err
	}

	// Apply safe mapping-level defaults in deterministic order
	for _, path := range slices.Sorted(maps.Keys(spec.Defaults)) {
		if path == "meta.profile[0]" && effectiveCanonical != "" {
			if v, ok := spec.Defaults[path].(string); ok && v != effectiveCanonical && !strings.HasPrefix(v, effectiveCanonical+"|") {
				return nil, fmt.Errorf("mapping %q default %q (%q) overrides the profile canonical %q; declare the profile instead", spec.Name, path, v, effectiveCanonical)
			}
		}
		cloned, err := cloneValueErr(spec.Defaults[path], 0)
		if err != nil {
			return nil, fmt.Errorf("applying default %q: %w", path, err)
		}
		if err := setPathValue(out, path, cloned, prof, ""); err != nil {
			return nil, fmt.Errorf("applying default %q: %w", path, err)
		}
	}

	// Apply field mappings in deterministic order so array slices (e.g. identifier[])
	// are emitted consistently across runs.
	for _, fieldName := range slices.Sorted(maps.Keys(spec.Fields)) {
		fm := spec.Fields[fieldName]
		rawVal, exists := lookupSourceValue(source, fieldName)
		rules := fm.Rules()
		for _, rule := range rules {
			val := rawVal
			hasVal := exists && val != nil && val != ""
			if !hasVal {
				if rule.Default != nil {
					val = rule.Default
					hasVal = true
				} else if rule.Required {
					return nil, fmt.Errorf("required source field %q is missing for target %q", fieldName, rule.Target)
				} else {
					continue
				}
			}

			transformed, err := e.applyForwardTransform(val, rule)
			if err != nil {
				return nil, fmt.Errorf("field %q -> %q: %w", fieldName, rule.Target, err)
			}
			cloned, err := cloneValueErr(transformed, 0)
			if err != nil {
				return nil, fmt.Errorf("field %q -> %q: %w", fieldName, rule.Target, err)
			}
			if err := setPathValue(out, rule.Target, cloned, prof, rule.System); err != nil {
				return nil, fmt.Errorf("setting %q: %w", rule.Target, err)
			}
		}
	}

	// Derive resource id from id_field if not explicitly mapped
	if _, hasID := out["id"]; !hasID && spec.IDField != "" {
		if idVal, ok := lookupSourceValue(source, spec.IDField); ok && idVal != nil && fmt.Sprint(idVal) != "" {
			out["id"] = sanitizeFHIRID(fmt.Sprint(idVal))
		}
	}

	return out, nil
}

// FromFHIR converts a FHIR R4 resource back into the application's field structure.
func (e *Engine) FromFHIR(mappingName string, fhirResource map[string]any) (map[string]any, error) {
	if e == nil {
		return nil, fmt.Errorf("mapping engine is not initialized; use NewEngine")
	}
	e.mu.RLock()
	spec, ok := e.specs[mappingName]
	e.mu.RUnlock()
	if !ok {
		return nil, MissingMappingError(mappingName, e.Names())
	}
	return e.ReverseTransform(spec, fhirResource)
}

// ReverseTransform applies the same mapping revision used for inbound validation.
func (e *Engine) ReverseTransform(spec *MappingSpec, fhirResource map[string]any) (map[string]any, error) {
	if spec == nil {
		return nil, fmt.Errorf("mapping spec is nil")
	}
	prof, err := e.resolveProfile(spec)
	if err != nil {
		return nil, err
	}
	if len(fhirResource) == 0 {
		return nil, fmt.Errorf("mapping %q: FHIR resource is empty", spec.Name)
	}
	// Accept resources built with typed Go slices/maps ([]map[string]any,
	// []string, ...) by normalizing to JSON-shaped values first; without
	// this those values were silently dropped.
	normalized, err := normalizeFHIRValue(fhirResource)
	if err != nil {
		return nil, fmt.Errorf("mapping %q: %w", spec.Name, err)
	}
	fhirResource = normalized.(map[string]any)

	identity := prof.Identity()
	resType, _ := fhirResource["resourceType"].(string)
	if identity.ResourceType != "" {
		if resType == "" {
			return nil, fmt.Errorf("mapping %q: FHIR resource must declare resourceType %q", spec.Name, identity.ResourceType)
		}
		if !strings.EqualFold(resType, identity.ResourceType) {
			return nil, fmt.Errorf("mapping %q is for %q but the FHIR resource is %q", spec.Name, identity.ResourceType, resType)
		}
		resType = identity.ResourceType
	}
	if err := validateTargetSlices(spec, prof, resType); err != nil {
		return nil, err
	}

	out := make(map[string]any)
	mappedRoots := map[string]bool{
		"resourceType": true,
		"meta":         true,
	}
	for path := range spec.Defaults {
		if segs, err := parsePath(path); err == nil && len(segs) > 0 {
			mappedRoots[segs[0].name] = true
		}
	}

	for _, fieldName := range slices.Sorted(maps.Keys(spec.Fields)) {
		fm := spec.Fields[fieldName]
		rules := fm.Rules()
		var collectedParts []string
		var gotValue any
		var firstDefault any
		required := false
		isMultiSplit := len(rules) > 1 && allNameSplitRules(rules)

		for _, rule := range rules {
			segs, err := parsePath(rule.Target)
			if err != nil {
				return nil, fmt.Errorf("mapping %q field %q: %w", spec.Name, fieldName, err)
			}
			if len(segs) > 0 {
				mappedRoots[segs[0].name] = true
			}
			if rule.Required {
				required = true
			}
			if firstDefault == nil {
				firstDefault = rule.Default
			}
			raw, found := getPathValue(fhirResource, rule.Target, prof, rule.System)
			if !found || raw == nil {
				continue
			}
			inv := e.applyReverseTransform(raw, rule)
			if isMultiSplit {
				if s := strings.TrimSpace(fmt.Sprint(inv)); s != "" {
					collectedParts = append(collectedParts, s)
				}
			} else if gotValue == nil {
				gotValue = inv
			}
		}

		foundAny := len(collectedParts) > 0 || gotValue != nil
		if !foundAny && !required && firstDefault != nil {
			gotValue = firstDefault
			foundAny = true
		}
		if !foundAny && required {
			return nil, fmt.Errorf("mapping %q field %q: required FHIR value is missing", spec.Name, fieldName)
		}
		if isMultiSplit && len(collectedParts) > 0 {
			setNestedAppField(out, fieldName, strings.Join(collectedParts, " "))
		} else if gotValue != nil {
			cloned, err := cloneValueErr(gotValue, 0)
			if err != nil {
				return nil, fmt.Errorf("mapping %q field %q: %w", spec.Name, fieldName, err)
			}
			setNestedAppField(out, fieldName, cloned)
		}
	}

	if spec.PreserveUnmapped {
		unmapped := make(map[string]any)
		for k, v := range fhirResource {
			if !mappedRoots[k] {
				cloned, err := cloneValueErr(v, 0)
				if err != nil {
					return nil, fmt.Errorf("mapping %q: preserving unmapped field %q: %w", spec.Name, k, err)
				}
				unmapped[k] = cloned
			}
		}
		if len(unmapped) > 0 {
			out["_unmapped_fhir"] = unmapped
		}
	}

	return out, nil
}

// validateTargetSlices rejects named-slice targets whose discriminator
// cannot be resolved (for example identifier[shaNumer]): those previously
// produced entries with no system that also could not be read back.
func validateTargetSlices(spec *MappingSpec, prof profiles.MappingProfile, resType string) error {
	check := func(path, explicitSystem, where string) error {
		segs, err := parsePath(path)
		if err != nil {
			return fmt.Errorf("mapping %q %s: %w", spec.Name, where, err)
		}
		for _, seg := range segs {
			if seg.sliceName == "" {
				continue
			}
			if _, discVal := resolveSliceDiscriminator(prof, resType, seg.name, seg.sliceName, explicitSystem); discVal == "" {
				known := ""
				if seg.name == "identifier" {
					names := make([]string, 0, len(terminology.KenyaIdentifierSystems))
					for name := range terminology.KenyaIdentifierSystems {
						names = append(names, name)
					}
					slices.Sort(names)
					known = fmt.Sprintf(" (known identifier slices: %s)%s", strings.Join(names, ", "), suggest.Hint(seg.sliceName, names))
				}
				return fmt.Errorf("mapping %q %s target %q: unknown slice %q on %s.%s%s", spec.Name, where, path, seg.sliceName, resType, seg.name, known)
			}
		}
		return nil
	}
	for path := range spec.Defaults {
		if err := check(path, "", "default"); err != nil {
			return err
		}
	}
	for fieldName, fm := range spec.Fields {
		for _, rule := range fm.Rules() {
			if err := check(rule.Target, rule.System, fmt.Sprintf("field %q", fieldName)); err != nil {
				return err
			}
		}
	}
	return nil
}

func allNameSplitRules(rules []TargetRule) bool {
	for _, r := range rules {
		if r.Transform != "split_name_given" && r.Transform != "split_name_family" {
			return false
		}
	}
	return true
}

func (e *Engine) applyForwardTransform(val any, rule TargetRule) (any, error) {
	if rule.ConceptMap != "" {
		coding, err := e.terminology.Translate(rule.ConceptMap, fmt.Sprint(val))
		if err != nil {
			return nil, err
		}
		switch rule.Transform {
		case "codeable_concept":
			return map[string]any{
				"coding": []any{map[string]any{"system": coding.System, "code": coding.Code, "display": coding.Display}},
				"text":   coding.Display,
			}, nil
		case "coding":
			return map[string]any{"system": coding.System, "code": coding.Code, "display": coding.Display}, nil
		default:
			return coding.Code, nil
		}
	}

	switch rule.Transform {
	case "", "identity":
		if rule.ReferenceResource != "" {
			return formatReference(rule.ReferenceResource, fmt.Sprint(val)), nil
		}
		return val, nil
	case "date":
		if t, ok := val.(time.Time); ok {
			return t.Format("2006-01-02"), nil
		}
		return normalizeDate(fmt.Sprint(val))
	case "datetime":
		if t, ok := val.(time.Time); ok {
			return t.UTC().Format(time.RFC3339), nil
		}
		return normalizeDateTime(fmt.Sprint(val))
	case "lower":
		return strings.ToLower(strings.TrimSpace(fmt.Sprint(val))), nil
	case "upper":
		return strings.ToUpper(strings.TrimSpace(fmt.Sprint(val))), nil
	case "trim":
		return strings.TrimSpace(fmt.Sprint(val)), nil
	case "split_name_given":
		parts := strings.Fields(fmt.Sprint(val))
		if len(parts) <= 1 {
			given := make([]any, 0, len(parts))
			for _, p := range parts {
				given = append(given, p)
			}
			return given, nil
		}
		// Return slice of given names (all except family name).
		given := make([]any, 0, len(parts)-1)
		for _, p := range parts[:len(parts)-1] {
			given = append(given, p)
		}
		return given, nil
	case "split_name_family":
		parts := strings.Fields(fmt.Sprint(val))
		if len(parts) == 0 {
			return "", nil
		}
		return parts[len(parts)-1], nil
	case "kenya_phone":
		return normalizeKenyaPhone(fmt.Sprint(val)), nil
	case "reference":
		res := rule.ReferenceResource
		if res == "" {
			return map[string]any{"reference": fmt.Sprint(val)}, nil
		}
		return formatReference(res, fmt.Sprint(val)), nil
	case "codeable_concept":
		s := fmt.Sprint(val)
		coding := map[string]any{"code": s}
		if rule.System != "" {
			coding["system"] = rule.System
		}
		return map[string]any{
			"coding": []any{coding},
			"text":   s,
		}, nil
	case "coding":
		s := fmt.Sprint(val)
		coding := map[string]any{"code": s}
		if rule.System != "" {
			coding["system"] = rule.System
		}
		return coding, nil
	case "money_kes":
		if num, ok := val.(json.Number); ok {
			return map[string]any{"value": num, "currency": "KES"}, nil
		}
		num, err := toFloat64(val)
		if err != nil {
			return nil, fmt.Errorf("invalid KES amount %v: %w", val, err)
		}
		return map[string]any{"value": num, "currency": "KES"}, nil
	default:
		return nil, fmt.Errorf("unknown transform %q", rule.Transform)
	}
}

func (e *Engine) applyReverseTransform(val any, rule TargetRule) any {
	if rule.ConceptMap != "" {
		code := extractCode(val)
		if local, ok := e.terminology.ReverseTranslate(rule.ConceptMap, code); ok {
			return local
		}
		return code
	}

	switch rule.Transform {
	case "split_name_given":
		if arr, ok := val.([]any); ok {
			parts := make([]string, 0, len(arr))
			for _, item := range arr {
				parts = append(parts, fmt.Sprint(item))
			}
			return strings.Join(parts, " ")
		}
		return fmt.Sprint(val)
	case "reference":
		return unwrapReference(val)
	case "codeable_concept", "coding":
		return extractCode(val)
	case "money_kes":
		if m, ok := val.(map[string]any); ok {
			if v, has := m["value"]; has {
				return v
			}
		}
		return val
	default:
		if rule.ReferenceResource != "" {
			return unwrapReference(val)
		}
		return val
	}
}

func formatReference(resourceType, rawID string) map[string]any {
	s := strings.TrimSpace(rawID)
	if strings.Contains(s, "/") || strings.HasPrefix(s, "urn:uuid:") {
		return map[string]any{"reference": s}
	}
	return map[string]any{"reference": resourceType + "/" + s}
}

func unwrapReference(val any) any {
	if m, ok := val.(map[string]any); ok {
		if ref, has := m["reference"].(string); has {
			if idx := strings.LastIndex(ref, "/"); idx >= 0 {
				return ref[idx+1:]
			}
			return ref
		}
	}
	return val
}

func extractCode(val any) string {
	switch v := val.(type) {
	case string:
		return v
	case map[string]any:
		if c, ok := v["code"].(string); ok {
			return c
		}
		if codings, ok := v["coding"].([]any); ok && len(codings) > 0 {
			if first, ok := codings[0].(map[string]any); ok {
				if c, ok := first["code"].(string); ok {
					return c
				}
			}
		}
		if t, ok := v["text"].(string); ok {
			return t
		}
	}
	return fmt.Sprint(val)
}

func normalizeDate(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	layouts := []string{"2006-01-02", time.RFC3339, "02/01/2006", "2006/01/02", "2006-01", "2006"}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			if layout == "2006" {
				return t.Format("2006"), nil
			}
			if layout == "2006-01" {
				return t.Format("2006-01"), nil
			}
			return t.Format("2006-01-02"), nil
		}
	}
	return "", fmt.Errorf("invalid FHIR date %q", raw)
}

func normalizeDateTime(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	layouts := []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02"}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			if layout == "2006-01-02" {
				return t.Format("2006-01-02T00:00:00Z"), nil
			}
			return t.UTC().Format(time.RFC3339), nil
		}
	}
	return "", fmt.Errorf("invalid FHIR dateTime %q", raw)
}

func normalizeKenyaPhone(raw string) string {
	s := strings.ReplaceAll(strings.TrimSpace(raw), " ", "")
	s = strings.ReplaceAll(s, "-", "")
	if strings.HasPrefix(s, "07") || strings.HasPrefix(s, "01") {
		return "+254" + s[1:]
	}
	if strings.HasPrefix(s, "254") {
		return "+" + s
	}
	return s
}

func toFloat64(val any) (float64, error) {
	switch v := val.(type) {
	case float64:
		return v, nil
	case float32:
		return float64(v), nil
	case int:
		return float64(v), nil
	case int64:
		return float64(v), nil
	case string:
		return strconv.ParseFloat(strings.TrimSpace(v), 64)
	default:
		return 0, fmt.Errorf("unsupported numeric type %T", val)
	}
}

var fhirIDSanitizer = regexp.MustCompile(`[^A-Za-z0-9\-\.]`)

func sanitizeFHIRID(raw string) string {
	s := fhirIDSanitizer.ReplaceAllString(strings.TrimSpace(raw), "-")
	if len(s) > 64 {
		s = s[:64]
	}
	return s
}

// pathSegment represents one step in a FHIR target path such as identifier[0] or identifier[shaNumber].
type pathSegment struct {
	name      string
	hasIndex  bool
	index     int
	sliceName string
}

func parsePath(path string) ([]pathSegment, error) {
	if len(path) > 1024 {
		return nil, fmt.Errorf("mapping path exceeds 1024 bytes")
	}
	parts := strings.Split(path, ".")
	if len(parts) > 64 {
		return nil, fmt.Errorf("mapping path exceeds 64 segments")
	}
	segs := make([]pathSegment, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			return nil, fmt.Errorf("empty segment in path %q", path)
		}
		lb := strings.Index(part, "[")
		if lb < 0 {
			if !pathSegmentNamePattern.MatchString(part) {
				return nil, fmt.Errorf("invalid element name %q in path %q", part, path)
			}
			segs = append(segs, pathSegment{name: part})
			continue
		}
		if !pathSegmentNamePattern.MatchString(part[:lb]) {
			return nil, fmt.Errorf("invalid element name %q in path %q", part[:lb], path)
		}
		rb := strings.Index(part, "]")
		if lb == 0 || rb != len(part)-1 || rb <= lb+1 {
			return nil, fmt.Errorf("malformed bracket in path %q", path)
		}
		name := part[:lb]
		inner := part[lb+1 : rb]
		if idx, err := strconv.Atoi(inner); err == nil {
			if idx < 0 || idx > 1023 {
				return nil, fmt.Errorf("array index outside 0..1023 in %q", path)
			}
			segs = append(segs, pathSegment{name: name, hasIndex: true, index: idx})
		} else {
			if !sliceNamePattern.MatchString(inner) {
				return nil, fmt.Errorf("invalid slice name in %q", path)
			}
			segs = append(segs, pathSegment{name: name, sliceName: inner})
		}
	}
	return segs, nil
}

func lookupSourceValue(source map[string]any, fieldPath string) (any, bool) {
	if v, ok := source[fieldPath]; ok {
		return v, true
	}
	parts := strings.Split(fieldPath, ".")
	var cur any = source
	for _, p := range parts {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		v, exists := m[p]
		if !exists {
			return nil, false
		}
		cur = v
	}
	return cur, true
}

func setNestedAppField(out map[string]any, fieldPath string, val any) {
	parts := strings.Split(fieldPath, ".")
	cur := out
	for i := 0; i < len(parts)-1; i++ {
		next, ok := cur[parts[i]].(map[string]any)
		if !ok {
			next = make(map[string]any)
			cur[parts[i]] = next
		}
		cur = next
	}
	cur[parts[len(parts)-1]] = val
}

func setPathValue(root map[string]any, path string, val any, prof profiles.MappingProfile, explicitSystem string) error {
	segs, err := parsePath(path)
	if err != nil {
		return err
	}
	cur := root
	resType, _ := root["resourceType"].(string)

	for i, seg := range segs {
		isLast := i == len(segs)-1
		if !seg.hasIndex && seg.sliceName == "" {
			if isLast {
				cur[seg.name] = val
				return nil
			}
			next, ok := cur[seg.name].(map[string]any)
			if !ok {
				if existing, present := cur[seg.name]; present && existing != nil {
					return fmt.Errorf("path %q conflicts with the scalar value already set at %q", path, seg.name)
				}
				next = make(map[string]any)
				cur[seg.name] = next
			}
			cur = next
			continue
		}

		// Array element (either numeric index or named slice)
		arr, _ := cur[seg.name].([]any)
		var targetIdx int

		if seg.hasIndex {
			targetIdx = seg.index
			for len(arr) <= targetIdx {
				arr = append(arr, map[string]any{})
			}
			if explicitSystem != "" && seg.name == "identifier" {
				if m, ok := arr[targetIdx].(map[string]any); ok {
					m["system"] = explicitSystem
				}
			}
		} else {
			// Named slice: find existing item matching slice discriminator or append new one
			discField, discVal := resolveSliceDiscriminator(prof, resType, seg.name, seg.sliceName, explicitSystem)
			targetIdx = -1
			for idx, item := range arr {
				if m, ok := item.(map[string]any); ok && discVal != "" && m[discField] == discVal {
					targetIdx = idx
					break
				}
			}
			if targetIdx == -1 {
				item := map[string]any{}
				if discVal != "" {
					item[discField] = discVal
				}
				arr = append(arr, item)
				targetIdx = len(arr) - 1
			}
		}

		if isLast {
			arr[targetIdx] = val
			cur[seg.name] = arr
			return nil
		}

		nextMap, ok := arr[targetIdx].(map[string]any)
		if !ok {
			if existing := arr[targetIdx]; existing != nil {
				return fmt.Errorf("path %q conflicts with the scalar value already set at %q", path, seg.name)
			}
			nextMap = make(map[string]any)
			arr[targetIdx] = nextMap
		}
		cur[seg.name] = arr
		cur = nextMap
	}
	return nil
}

func getPathValue(root map[string]any, path string, prof profiles.MappingProfile, explicitSystem string) (any, bool) {
	segs, err := parsePath(path)
	if err != nil {
		return nil, false
	}
	var cur any = root
	resType, _ := root["resourceType"].(string)

	for _, seg := range segs {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		next, exists := m[seg.name]
		if !exists {
			return nil, false
		}
		if !seg.hasIndex && seg.sliceName == "" {
			cur = next
			continue
		}
		arr, ok := next.([]any)
		if !ok {
			return nil, false
		}
		if seg.hasIndex {
			if seg.index < 0 || seg.index >= len(arr) {
				return nil, false
			}
			cur = arr[seg.index]
		} else {
			discField, discVal := resolveSliceDiscriminator(prof, resType, seg.name, seg.sliceName, explicitSystem)
			found := false
			for _, item := range arr {
				if im, ok := item.(map[string]any); ok && discVal != "" && im[discField] == discVal {
					cur = im
					found = true
					break
				}
			}
			if !found {
				return nil, false
			}
		}
	}
	return cur, true
}

func resolveSliceDiscriminator(prof profiles.MappingProfile, resType, fieldName, sliceName, explicitSystem string) (string, string) {
	if explicitSystem != "" {
		if fieldName == "extension" {
			return "url", explicitSystem
		}
		return "system", explicitSystem
	}
	sd := prof.Slice(resType+"."+fieldName, sliceName)
	if sd.ExtensionURL != "" {
		return "url", sd.ExtensionURL
	}
	if sd.FixedSystem != "" {
		return "system", sd.FixedSystem
	}
	if fieldName == "extension" {
		if extURL := prof.ExtensionURL(sliceName); extURL != "" {
			return "url", extURL
		}
	}
	if sys, ok := terminology.KenyaIdentifierSystems[sliceName]; ok {
		return "system", sys
	}
	return "system", ""
}

var sliceNamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)

// pathSegmentNamePattern matches FHIR element names (camelCase identifiers
// starting lowercase). Targets such as "Gender" or "birth date" can never be
// FHIR elements and would otherwise be emitted verbatim into the resource.
var pathSegmentNamePattern = regexp.MustCompile(`^[a-z][A-Za-z0-9]*$`)

func cloneSpec(s *MappingSpec) *MappingSpec {
	c := *s
	if s.Defaults != nil {
		c.Defaults = cloneValue(s.Defaults).(map[string]any)
	}
	c.Fields = make(map[string]FieldMapping, len(s.Fields))
	for key, field := range s.Fields {
		field.Default = cloneValue(field.Default)
		field.Targets = append([]TargetRule(nil), field.Targets...)
		for i := range field.Targets {
			field.Targets[i].Default = cloneValue(field.Targets[i].Default)
		}
		c.Fields[key] = field
	}
	return &c
}

// cloneValue returns an independent copy of a decoded JSON value. Values
// nested deeper than limits.MaxJSONDepth (including cyclic values, which
// only terminate at the depth limit) clone to nil: the shared reference must
// never escape, or later mutation would leak into the caller's input and into
// other transform results. Transform paths use cloneValueErr to fail loudly
// instead.
func cloneValue(v any) any {
	c, err := cloneValueErr(v, 0)
	if err != nil {
		return nil
	}
	return c
}

func cloneValueErr(v any, depth int) (any, error) {
	if depth > limits.MaxJSONDepth {
		return nil, fmt.Errorf("value exceeds maximum nesting depth %d", limits.MaxJSONDepth)
	}
	switch x := v.(type) {
	case map[string]any:
		m := make(map[string]any, len(x))
		for k, value := range x {
			cloned, err := cloneValueErr(value, depth+1)
			if err != nil {
				return nil, err
			}
			m[k] = cloned
		}
		return m, nil
	case []any:
		a := make([]any, len(x))
		for i, value := range x {
			cloned, err := cloneValueErr(value, depth+1)
			if err != nil {
				return nil, err
			}
			a[i] = cloned
		}
		return a, nil
	case []string:
		return slices.Clone(x), nil
	case map[string]string:
		return maps.Clone(x), nil
	case []map[string]any:
		a := make([]map[string]any, len(x))
		for i, m := range x {
			cloned, err := cloneValueErr(m, depth+1)
			if err != nil {
				return nil, err
			}
			a[i], _ = cloned.(map[string]any)
		}
		return a, nil
	default:
		return v, nil
	}
}

// normalizeFHIRValue converts Go-typed containers ([]map[string]any,
// []string, map[string]string, other slices/maps) into the JSON-shaped
// []any / map[string]any forms the path walker understands, deep-copying as
// it goes. Without this a naturally constructed Go resource lost most of its
// fields on reverse mapping without any error.
func normalizeFHIRValue(v any) (any, error) { return normalizeFHIRDepth(v, 0) }

func normalizeFHIRDepth(v any, depth int) (any, error) {
	if depth > limits.MaxJSONDepth {
		return nil, fmt.Errorf("FHIR value exceeds maximum nesting depth %d", limits.MaxJSONDepth)
	}
	switch x := v.(type) {
	case map[string]any:
		m := make(map[string]any, len(x))
		for k, value := range x {
			normalized, err := normalizeFHIRDepth(value, depth+1)
			if err != nil {
				return nil, err
			}
			m[k] = normalized
		}
		return m, nil
	case map[string]string:
		m := make(map[string]any, len(x))
		for k, value := range x {
			m[k] = value
		}
		return m, nil
	case []any:
		a := make([]any, len(x))
		for i, value := range x {
			normalized, err := normalizeFHIRDepth(value, depth+1)
			if err != nil {
				return nil, err
			}
			a[i] = normalized
		}
		return a, nil
	case []string:
		a := make([]any, len(x))
		for i, value := range x {
			a[i] = value
		}
		return a, nil
	case []map[string]any:
		a := make([]any, len(x))
		for i, item := range x {
			normalized, err := normalizeFHIRDepth(item, depth+1)
			if err != nil {
				return nil, err
			}
			a[i] = normalized
		}
		return a, nil
	default:
		rv := reflect.ValueOf(v)
		switch rv.Kind() {
		case reflect.Slice, reflect.Array:
			a := make([]any, rv.Len())
			for i := 0; i < rv.Len(); i++ {
				normalized, err := normalizeFHIRDepth(rv.Index(i).Interface(), depth+1)
				if err != nil {
					return nil, err
				}
				a[i] = normalized
			}
			return a, nil
		case reflect.Map:
			if rv.Type().Key().Kind() == reflect.String {
				m := make(map[string]any, rv.Len())
				iter := rv.MapRange()
				for iter.Next() {
					normalized, err := normalizeFHIRDepth(iter.Value().Interface(), depth+1)
					if err != nil {
						return nil, err
					}
					m[iter.Key().String()] = normalized
				}
				return m, nil
			}
		}
		return v, nil
	}
}
