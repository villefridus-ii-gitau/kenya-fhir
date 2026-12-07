package mapping

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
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
		if idVal, ok := lookupSourceValue(source, spec.IDField); ok && idVal != nil {
			if !isScalarValue(idVal) {
				rv := reflect.ValueOf(idVal)
				isNil := (rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface || rv.Kind() == reflect.Map || rv.Kind() == reflect.Slice) && rv.IsNil()
				if !isNil {
					return nil, fmt.Errorf("mapping %q id_field %q must be a scalar value, got %T", spec.Name, spec.IDField, idVal)
				}
			} else if s := fmt.Sprint(idVal); strings.TrimSpace(s) != "" {
				out["id"] = sanitizeFHIRID(s)
			}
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
		key, err := scalarString(val)
		if err != nil {
			return nil, fmt.Errorf("concept_map %q: %w", rule.ConceptMap, err)
		}
		coding, err := e.terminology.Translate(rule.ConceptMap, key)
		if err != nil {
			if trimmed := strings.TrimSpace(key); trimmed != key {
				if retry, retryErr := e.terminology.Translate(rule.ConceptMap, trimmed); retryErr == nil {
					coding, err = retry, nil
				}
			}
		}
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
			refType, refVal, err := e.referenceParts(rule, val)
			if err != nil {
				return nil, err
			}
			return formatReference(refType, refVal), nil
		}
		return val, nil
	case "date":
		if t, ok := val.(time.Time); ok {
			return t.Format("2006-01-02"), nil
		}
		s, err := scalarString(val)
		if err != nil {
			return nil, err
		}
		return normalizeDate(s)
	case "datetime":
		if t, ok := val.(time.Time); ok {
			return t.UTC().Format(time.RFC3339), nil
		}
		s, err := scalarString(val)
		if err != nil {
			return nil, err
		}
		return normalizeDateTime(s)
	case "lower":
		s, err := scalarString(val)
		if err != nil {
			return nil, err
		}
		return strings.ToLower(strings.TrimSpace(s)), nil
	case "upper":
		s, err := scalarString(val)
		if err != nil {
			return nil, err
		}
		return strings.ToUpper(strings.TrimSpace(s)), nil
	case "trim":
		s, err := scalarString(val)
		if err != nil {
			return nil, err
		}
		return strings.TrimSpace(s), nil
	case "split_name_given":
		s, err := scalarString(val)
		if err != nil {
			return nil, err
		}
		parts := strings.Fields(s)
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
		s, err := scalarString(val)
		if err != nil {
			return nil, err
		}
		parts := strings.Fields(s)
		if len(parts) == 0 {
			return "", nil
		}
		return parts[len(parts)-1], nil
	case "kenya_phone":
		s, err := scalarString(val)
		if err != nil {
			return nil, err
		}
		return normalizeKenyaPhone(s)
	case "reference":
		refType, refVal, err := e.referenceParts(rule, val)
		if err != nil {
			return nil, err
		}
		if refType == "" {
			return map[string]any{"reference": refVal}, nil
		}
		return formatReference(refType, refVal), nil
	case "codeable_concept":
		s, err := scalarString(val)
		if err != nil {
			return nil, err
		}
		coding := map[string]any{"code": s}
		if rule.System != "" {
			coding["system"] = rule.System
		}
		return map[string]any{
			"coding": []any{coding},
			"text":   s,
		}, nil
	case "coding":
		s, err := scalarString(val)
		if err != nil {
			return nil, err
		}
		coding := map[string]any{"code": s}
		if rule.System != "" {
			coding["system"] = rule.System
		}
		return coding, nil
	case "money_kes":
		if num, ok := val.(json.Number); ok {
			return map[string]any{"value": num, "currency": "KES"}, nil
		}
		if iv, ok := integerString(val); ok {
			return map[string]any{"value": json.Number(iv), "currency": "KES"}, nil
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

// scalarString renders a scalar source value for string transforms. Maps,
// slices and typed nils are errors instead of Go-syntax strings such as
// "map[]" or "<nil>" leaking into FHIR output.
func scalarString(val any) (string, error) {
	if val == nil {
		return "", fmt.Errorf("expected a scalar value, got nil")
	}
	switch v := val.(type) {
	case string:
		return v, nil
	case json.Number:
		return v.String(), nil
	}
	rv := reflect.ValueOf(val)
	switch rv.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice, reflect.UnsafePointer:
		if rv.IsNil() {
			return "", fmt.Errorf("expected a scalar value, got nil %T", val)
		}
	}
	if s, ok := val.(fmt.Stringer); ok {
		return s.String(), nil
	}
	switch rv.Kind() {
	case reflect.Bool,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return fmt.Sprint(val), nil
	}
	return "", fmt.Errorf("expected a scalar value, got %T", val)
}

func integerString(val any) (string, bool) {
	rv := reflect.ValueOf(val)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(rv.Int(), 10), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.FormatUint(rv.Uint(), 10), true
	}
	return "", false
}

func isScalarValue(val any) bool {
	if val == nil {
		return false
	}
	switch val.(type) {
	case string, json.Number, bool,
		int, int8, int16, int32, int64,
		uint, uint8, uint16, uint32, uint64,
		float32, float64:
		return true
	}
	_, isStringer := val.(fmt.Stringer)
	return isStringer
}

// referenceParts validates and canonicalizes a reference transform's inputs.
func (e *Engine) referenceParts(rule TargetRule, val any) (string, string, error) {
	s, err := scalarString(val)
	if err != nil {
		return "", "", err
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return "", "", fmt.Errorf("empty reference value")
	}
	if strings.Contains(s, "\\") {
		return "", "", fmt.Errorf("invalid reference %q", s)
	}
	for _, seg := range strings.Split(s, "/") {
		if seg == ".." || seg == "." {
			return "", "", fmt.Errorf("invalid reference %q", s)
		}
	}
	resType := strings.TrimSpace(rule.ReferenceResource)
	if resType != "" && e != nil && e.profiles != nil {
		if canonical, ok := e.profiles.CanonicalResourceType(resType); ok {
			resType = canonical
		} else if !resourceTypeNamePattern.MatchString(resType) {
			return "", "", fmt.Errorf("invalid reference_resource %q", rule.ReferenceResource)
		}
	}
	return resType, s, nil
}

var resourceTypeNamePattern = regexp.MustCompile(`^[A-Z][A-Za-z0-9]*$`)

func (e *Engine) applyReverseTransform(val any, rule TargetRule) any {
	if rule.ConceptMap != "" {
		candidates := extractCodings(val)
		for _, cand := range candidates {
			if local, ok := e.terminology.ReverseTranslateInSystem(rule.ConceptMap, cand.system, cand.code); ok {
				return local
			}
		}
		if len(candidates) > 0 {
			return candidates[0].code
		}
		return extractCode(val)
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

type codingCandidate struct{ system, code string }

// extractCodings lists every coding carried by a value (bare code string,
// Coding, or CodeableConcept), in preference order, so reverse ConceptMap
// translation can skip codings from the wrong code system instead of
// trusting the first one blindly.
func extractCodings(val any) []codingCandidate {
	switch v := val.(type) {
	case string:
		return []codingCandidate{{"", v}}
	case map[string]any:
		var out []codingCandidate
		system, _ := v["system"].(string)
		if c, ok := v["code"].(string); ok {
			out = append(out, codingCandidate{system, c})
		}
		if codings, ok := v["coding"].([]any); ok {
			for _, item := range codings {
				if m, ok := item.(map[string]any); ok {
					if c, ok := m["code"].(string); ok {
						sys, _ := m["system"].(string)
						out = append(out, codingCandidate{sys, c})
					}
				}
			}
		}
		if t, ok := v["text"].(string); ok {
			out = append(out, codingCandidate{"", t})
		}
		return out
	}
	return nil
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

func normalizeKenyaPhone(raw string) (string, error) {
	s := strings.NewReplacer(" ", "", "-", "", "(", "", ")", "", ".", "").Replace(strings.TrimSpace(raw))
	isDigits := func(v string) bool {
		if v == "" {
			return false
		}
		for _, r := range v {
			if r < '0' || r > '9' {
				return false
			}
		}
		return true
	}
	switch {
	case strings.HasPrefix(s, "+"):
		digits := s[1:]
		if !isDigits(digits) || len(digits) < 7 || len(digits) > 15 {
			return "", fmt.Errorf("invalid Kenyan phone number %q", raw)
		}
		return "+" + digits, nil
	case isDigits(s) && (strings.HasPrefix(s, "07") || strings.HasPrefix(s, "01")):
		if len(s) != 10 {
			return "", fmt.Errorf("invalid Kenyan phone number %q", raw)
		}
		return "+254" + s[1:], nil
	case isDigits(s) && strings.HasPrefix(s, "254") && len(s) == 12:
		return "+" + s, nil
	case isDigits(s) && len(s) == 9 && (s[0] == '7' || s[0] == '1'):
		return "+254" + s, nil
	case isDigits(s) && len(s) >= 11 && len(s) <= 15:
		return "+" + s, nil
	}
	return "", fmt.Errorf("invalid Kenyan phone number %q", raw)
}

func toFloat64(val any) (float64, error) {
	var f float64
	switch v := val.(type) {
	case float64:
		f = v
	case float32:
		f = float64(v)
	case int:
		f = float64(v)
	case int8:
		f = float64(v)
	case int16:
		f = float64(v)
	case int32:
		f = float64(v)
	case int64:
		f = float64(v)
	case uint:
		f = float64(v)
	case uint8:
		f = float64(v)
	case uint16:
		f = float64(v)
	case uint32:
		f = float64(v)
	case uint64:
		f = float64(v)
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return 0, err
		}
		f = parsed
	default:
		return 0, fmt.Errorf("unsupported numeric type %T", val)
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, fmt.Errorf("non-finite numeric value %v", val)
	}
	return f, nil
}

var fhirIDSanitizer = regexp.MustCompile(`[^A-Za-z0-9\-\.]`)

func sanitizeFHIRID(raw string) string {
	s := fhirIDSanitizer.ReplaceAllString(strings.TrimSpace(raw), "-")
	if len(s) > 64 {
		// Plain truncation would make distinct long IDs collide; keep a
		// hash suffix so the result stays unique within the 64-char limit.
		sum := sha256.Sum256([]byte(s))
		s = s[:55] + "-" + hex.EncodeToString(sum[:4])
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
