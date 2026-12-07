// Package validation implements FHIR R4 resource and Bundle conformance checking
// against the six Kenya Digital Health Agency (DHA) Implementation Guides.
package validation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	fhir "github.com/gofhir/validator/v2/pkg/validator"

	"github.com/villefridus-ii-gitau/kenya-fhir/internal/jsonutil"
	"github.com/villefridus-ii-gitau/kenya-fhir/internal/limits"
	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
	"github.com/villefridus-ii-gitau/kenya-fhir/terminology"
)

// Severity mirrors HL7 FHIR R4 IssueSeverity.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
	SeverityInfo    Severity = "information"
)

// Issue represents a single conformance, terminology, cardinality, or maturity notice.
type Issue struct {
	Severity Severity `json:"severity"`
	Code     string   `json:"code"`
	Path     string   `json:"path,omitempty"`
	Message  string   `json:"message"`
}

// ValidationResult aggregates validation issues for a resource or Bundle.
type ValidationResult struct {
	Valid          bool                       `json:"valid"`
	Guide          profiles.GuideID           `json:"guide"`
	GuideVersion   string                     `json:"guide_version"`
	GuideStatus    profiles.PublicationStatus `json:"guide_status"`
	BuildMaturity  profiles.BuildMaturity     `json:"build_maturity"`
	DependencyMode string                     `json:"dependency_mode"`
	ProfileURL     string                     `json:"profile_url,omitempty"`
	Issues         []Issue                    `json:"issues"`
}

// ErrorCount returns the number of error-level issues.
func (v ValidationResult) ErrorCount() int {
	n := 0
	for _, iss := range v.Issues {
		if iss.Severity == SeverityError {
			n++
		}
	}
	return n
}

// Validator applies the installed FHIR R4 packages locally. Each guide has its own
// terminology context because several guides publish different codes at the same URL.
type Validator struct {
	profiles     *profiles.Registry
	packageCache string
	terminology  *terminology.Registry
	mu           sync.Mutex
	local        map[profiles.GuideID]*compiledPackage
}

type compiledPackage struct {
	archive    *profiles.Archive
	expansions *terminology.Expansions
	load       func() (*fhir.Validator, error)
}

// Only the six immutable build inputs are shared across adapters. A replacement
// archive lives as long as its registry's validator and replaces the previous one.
var published sync.Map

// NewValidator uses the configured package cache and any explicitly registered external ValueSets.
func NewValidator(reg *profiles.Registry, terms *terminology.Registry) *Validator {
	return NewValidatorWithPackageCache(reg, os.Getenv("KENYA_FHIR_PACKAGE_CACHE"), terms)
}

// NewValidatorWithPackageCache uses the verified transitive HL7 packages in cache.
// An empty cache selects the R4 dependencies embedded by GoFHIR.
func NewValidatorWithPackageCache(reg *profiles.Registry, cache string, terminologyRegistry ...*terminology.Registry) *Validator {
	var terms *terminology.Registry
	if len(terminologyRegistry) > 0 {
		terms = terminologyRegistry[0]
	}
	if reg == nil {
		reg = profiles.NewRegistry()
	}
	return &Validator{profiles: reg, terminology: terms, packageCache: cache, local: make(map[profiles.GuideID]*compiledPackage)}
}

func (v *Validator) compiled(desc *profiles.GuideDescriptor, a *profiles.Archive) *compiledPackage {
	expansions := v.terminology.Expansions()
	create := func() *compiledPackage {
		return &compiledPackage{archive: a, expansions: expansions, load: sync.OnceValues(func() (*fhir.Validator, error) {
			options := []fhir.Option{fhir.WithVersion("4.0.1"), fhir.WithPackageData(a.Bytes()), fhir.WithUnresolvedPolicy(fhir.UnresolvedError)}
			if expansions != nil {
				options = append(options, fhir.WithTerminologyProvider(expansions))
			}
			cache := v.packageCache
			if cache != "" {
				if err := profiles.CheckDependencies(cache, desc); err != nil {
					return nil, err
				}
				options = append(options, fhir.WithBasePackages(fhir.PackageSpec{Name: "hl7.fhir.r4.core", Version: "4.0.1"}))
			} else {
				cache = os.DevNull
			}
			return fhir.New(append(options, fhir.WithPackagePath(cache))...)
		})}
	}
	id := desc.ID
	if a.Embedded() && v.packageCache == "" && expansions == nil {
		if cached, ok := published.Load(a); ok {
			return cached.(*compiledPackage)
		}
		p, _ := published.LoadOrStore(a, create())
		return p.(*compiledPackage)
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if p := v.local[id]; p != nil && p.archive == a && p.expansions == expansions {
		return p
	}
	v.local[id] = create()
	return v.local[id]
}

func (r *ValidationResult) fail(code, path, message string) {
	r.Valid = false
	r.Issues = append(r.Issues, Issue{Severity: SeverityError, Code: code, Path: path, Message: message})
}

// ensureRegistry makes the zero value of Validator usable. NewValidator and
// NewValidatorWithPackageCache remain the supported constructors.
func (v *Validator) ensureRegistry() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.profiles == nil {
		v.profiles = profiles.NewRegistry()
	}
}

// PrepareGuide loads a guide before the application begins accepting requests.
func (v *Validator) PrepareGuide(ctx context.Context, guide profiles.GuideID, version string) error {
	if v == nil {
		return fmt.Errorf("validator is not initialized; use NewValidator")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	v.ensureRegistry()
	desc, archive, _, err := v.profiles.ValidationTarget(guide, version, "")
	if err != nil {
		return err
	}
	if archive == nil {
		return fmt.Errorf("no package installed for guide %q", guide)
	}
	if _, err = v.compiled(desc, archive).load(); err != nil {
		return err
	}
	return ctx.Err()
}

// ValidateResource validates the resource and every profile it declares.
func (v *Validator) ValidateResource(guide profiles.GuideID, version, hint string, resource map[string]any) ValidationResult {
	return v.ValidateContext(context.Background(), guide, version, hint, resource)
}

// ValidateBundle validates a Bundle, including its entry resources.
func (v *Validator) ValidateBundle(guide profiles.GuideID, version string, bundle map[string]any) ValidationResult {
	if bundle["resourceType"] != "Bundle" {
		r := ValidationResult{Guide: guide}
		r.fail("NOT_A_BUNDLE", "resourceType", "expected a FHIR Bundle")
		return r
	}
	return v.ValidateContext(context.Background(), guide, version, "", bundle)
}

// ValidateContext honours caller cancellation and never downloads definitions or sends resource data.
func (v *Validator) ValidateContext(ctx context.Context, guide profiles.GuideID, version, hint string, resource map[string]any) ValidationResult {
	if v == nil {
		res := ValidationResult{Guide: guide, DependencyMode: "embedded-r4", Issues: []Issue{}}
		res.fail("VALIDATION_FAILED", "", "validator is not initialized; use NewValidator")
		return res
	}
	if ctx == nil {
		ctx = context.Background()
	}
	v.ensureRegistry()
	res := ValidationResult{Guide: guide, Valid: true, DependencyMode: "embedded-r4", Issues: []Issue{}}
	if v.packageCache != "" {
		res.DependencyMode = "pinned-cache"
	}
	if resource == nil {
		res.fail("EMPTY_RESOURCE", "", "resource is nil")
		return res
	}
	rt, _ := resource["resourceType"].(string)
	if rt == "" {
		res.fail("MISSING_RESOURCE_TYPE", "resourceType", "FHIR resource must declare resourceType")
		return res
	}
	if err := ctx.Err(); err != nil {
		res.fail("VALIDATION_FAILED", "", err.Error())
		return res
	}
	baseURL := "http://hl7.org/fhir/StructureDefinition/" + rt
	// Base-only validation is an explicit caller choice. An inbound declaration
	// alone cannot relax validation against the selected national guide.
	explicitBase := hint == baseURL || hint == baseURL+"|4.0.1"
	meta, _ := resource["meta"].(map[string]any)
	if hint == "" {
		switch p := meta["profile"].(type) {
		case []any:
			for _, value := range p {
				name, ok := value.(string)
				if !ok {
					continue
				}
				if hint == "" {
					hint = name
				}
				if len(p) == 1 {
					break
				}
				if _, _, _, err := v.profiles.ValidationTarget(guide, version, name); err == nil {
					hint = name
					break
				}
			}
		case []string:
			for _, name := range p {
				if hint == "" {
					hint = name
				}
				if len(p) == 1 {
					break
				}
				if _, _, _, err := v.profiles.ValidationTarget(guide, version, name); err == nil {
					hint = name
					break
				}
			}
		}
	}
	if hint == "" && rt != "Bundle" {
		hint = rt
	}
	lookup := hint
	if explicitBase {
		lookup = ""
	}
	desc, archive, p, err := v.profiles.ValidationTarget(guide, version, lookup)
	if explicitBase {
		p = profiles.ProfileIdentity{CanonicalURL: baseURL, Version: "4.0.1", ResourceType: rt}
		res.Issues = append(res.Issues, Issue{Severity: SeverityInfo, Code: "BASE_R4_PROFILE", Message: "The caller selected the base FHIR R4 resource profile."})
	}
	if desc != nil {
		res.Guide, res.GuideVersion, res.GuideStatus, res.BuildMaturity = desc.ID, desc.Version, desc.Status, desc.BuildMaturity
	}
	if err != nil {
		res.fail("PROFILE_RESOLUTION_ERROR", "meta.profile", err.Error())
		return res
	}
	if desc.Status == profiles.StatusDraft {
		res.Issues = append(res.Issues, Issue{Severity: SeverityWarning, Code: "DRAFT_IG_VERSION", Message: "The selected implementation guide has draft status."})
	}
	if desc.NotForPublication {
		res.Issues = append(res.Issues, Issue{Severity: SeverityInfo, Code: "CI_BUILD_NOTICE", Message: "The published package declares notForPublication."})
	}
	var options []fhir.ValidateOption
	if hint != "" {
		if p.ResourceType != rt {
			res.fail("RESOURCE_TYPE_MISMATCH", "resourceType", "resource type differs from the selected profile")
			return res
		}
		res.ProfileURL = p.CanonicalURL
		// meta.profile is validated by the engine already.
		if !declaresProfile(meta["profile"], p.CanonicalURL, p.Version) {
			options = append(options, fhir.ValidateWithCanonicalProfile(p.CanonicalURL+"|"+p.Version))
		}
	}
	if archive == nil {
		res.fail("PACKAGE_UNAVAILABLE", "", "no FHIR package is installed for the selected guide")
		return res
	}
	raw, err := json.Marshal(resource)
	if err != nil {
		res.fail("INVALID_JSON", "", err.Error())
		return res
	}
	if jsonutil.ExceedsDepth(raw, limits.MaxJSONDepth) {
		res.fail("NESTING_TOO_DEEP", "", "FHIR resource nesting exceeds the supported depth")
		return res
	}
	compiled, err := v.compiled(desc, archive).load()
	if err != nil {
		res.fail("PACKAGE_UNAVAILABLE", "", err.Error())
		return res
	}
	out, err := compiled.Validate(ctx, raw, options...)
	if err != nil {
		res.fail("VALIDATION_FAILED", "", err.Error())
		return res
	}
	for _, iss := range out.Issues {
		sev := Severity(iss.Severity)
		code := iss.MessageID
		if code == "" {
			code = string(iss.Code)
		}
		path := strings.Join(iss.Expression, ", ")
		switch code {
		case "CARDINALITY_MIN":
			code = "REQUIRED_FIELD_MISSING"
		case "CARDINALITY_MAX":
			code = "MAX_CARDINALITY_EXCEEDED"
		case "BINDING_REQUIRED", "BINDING_REQUIRED_NO_CODE", "BINDING_REQUIRED_NO_CODING":
			code = "TERMINOLOGY_BINDING_ERROR"
		case "PROFILE_NOT_FOUND", "HOLDER_PROFILE_NOT_FOUND":
			sev = SeverityError
		}
		if sev == "fatal" || sev == SeverityError {
			sev = SeverityError
			res.Valid = false
		}
		res.Issues = append(res.Issues, Issue{Severity: sev, Code: code, Path: path, Message: iss.Diagnostics})
	}
	if rt == "Patient" {
		if names, ok := resource["name"].([]any); ok {
			for i, raw := range names {
				name, _ := raw.(map[string]any)
				if f, ok := name["family"].(string); ok && strings.TrimSpace(f) == "" {
					res.fail("REQUIRED_FIELD_MISSING", fmt.Sprintf("Patient.name[%d].family", i), "family name is empty")
				}
			}
		}
		if date, ok := resource["birthDate"].(string); ok && !isValidFHIRDate(date) {
			res.fail("INVALID_DATE_FORMAT", "Patient.birthDate", "birthDate must be a valid FHIR calendar date")
		}
	}
	if rt == "Bundle" {
		// SDK callers can use typed slices and maps. Walk the same JSON shape
		// that the native validator evaluated when resolving Bundle references.
		var bundle map[string]any
		if err := jsonutil.Unmarshal(raw, &bundle); err != nil {
			res.fail("INVALID_JSON", "", err.Error())
			return res
		}
		v.checkEntries(ctx, &res, bundle, "Bundle", !explicitBase, 0)
	}
	return res
}

func (v *Validator) checkEntries(ctx context.Context, res *ValidationResult, bundle map[string]any, prefix string, applyImplicit bool, depth int) {
	if depth > limits.MaxJSONDepth {
		res.fail("NESTING_TOO_DEEP", prefix, "Bundle nesting exceeds the supported depth")
		return
	}
	entries, _ := bundle["entry"].([]any)
	targets := make(map[string]bool, len(entries))
	for _, raw := range entries {
		entry, _ := raw.(map[string]any)
		if s, ok := entry["fullUrl"].(string); ok {
			targets[s] = true
		}
	}
	for i, raw := range entries {
		if err := ctx.Err(); err != nil {
			res.fail("VALIDATION_FAILED", prefix, err.Error())
			return
		}
		entry, _ := raw.(map[string]any)
		resource, _ := entry["resource"].(map[string]any)
		if resource == nil {
			continue
		}
		path := fmt.Sprintf("%s.entry[%d].resource", prefix, i)
		// GoFHIR checks declared entry profiles in their Bundle context. Apply
		// the guide's default as well unless a declaration selects a profile
		// from this guide for the entry's resource type.
		meta, _ := resource["meta"].(map[string]any)
		rt, _ := resource["resourceType"].(string)
		if rt == "Bundle" {
			v.checkEntries(ctx, res, resource, path, applyImplicit, depth+1)
			continue
		}
		if applyImplicit && rt != "" && !v.declaresGuideProfile(res.Guide, rt, meta["profile"]) {
			if _, _, p, err := v.profiles.ValidationTarget(res.Guide, res.GuideVersion, rt); err == nil {
				child := v.ValidateContext(ctx, res.Guide, res.GuideVersion, p.ID, resource)
				for _, iss := range child.Issues {
					if iss.Severity == SeverityError {
						res.fail(iss.Code, path+"."+strings.TrimPrefix(iss.Path, rt+"."), iss.Message)
					}
				}
			} else if errors.Is(err, profiles.ErrAmbiguousProfile) {
				res.fail("PROFILE_RESOLUTION_ERROR", path+".meta.profile", err.Error())
			}
		}
		visitReferences(resource, func(ref string) {
			if strings.HasPrefix(ref, "urn:uuid:") && !targets[ref] {
				res.fail("UNRESOLVED_BUNDLE_REFERENCE", path, "internal reference has no matching Bundle entry")
			}
		})
	}
}

func (v *Validator) declaresGuideProfile(guide profiles.GuideID, resourceType string, declarations any) bool {
	list, _ := declarations.([]any)
	for _, value := range list {
		if name, ok := value.(string); ok && v.profiles.HasProfileCanonical(guide, resourceType, name) {
			return true
		}
	}
	return false
}

// normalizeSeverity maps a caller-supplied severity onto the FHIR
// OperationOutcome issue-severity codes (fatal|error|warning|information),
// tolerating casing and the SDK's own "info" spelling. Unknown values are
// errors, matching how a failed validation should surface.
func normalizeSeverity(s Severity) string {
	switch strings.ToLower(strings.TrimSpace(string(s))) {
	case "fatal":
		return "fatal"
	case "warning", "warn":
		return "warning"
	case "information", "info", "informational":
		return "information"
	default:
		return "error"
	}
}

// ToOperationOutcome converts a ValidationResult into an HL7 FHIR R4 OperationOutcome resource.
func ToOperationOutcome(res ValidationResult) map[string]any {
	issues := make([]any, 0, len(res.Issues))
	for _, iss := range res.Issues {
		entry := map[string]any{
			"severity":    normalizeSeverity(iss.Severity),
			"code":        "processing",
			"diagnostics": fmt.Sprintf("[%s] %s", iss.Code, iss.Message),
		}
		if iss.Path != "" {
			entry["expression"] = []any{iss.Path}
		}
		issues = append(issues, entry)
	}
	if len(issues) == 0 {
		if res.Valid {
			issues = append(issues, map[string]any{
				"severity":    "information",
				"code":        "informational",
				"diagnostics": "Validation succeeded with 0 issues",
			})
		} else {
			issues = append(issues, map[string]any{
				"severity":    "error",
				"code":        "exception",
				"diagnostics": "Validation failed without recorded issues (no validation result)",
			})
		}
	}
	return map[string]any{
		"resourceType": "OperationOutcome",
		"issue":        issues,
	}
}

func declaresProfile(value any, url, version string) bool {
	match := func(s string) bool { return s == url || s == url+"|"+version }
	switch list := value.(type) {
	case []any:
		for _, item := range list {
			if s, ok := item.(string); ok && match(s) {
				return true
			}
		}
	case []string:
		for _, s := range list {
			if match(s) {
				return true
			}
		}
	}
	return false
}

var fhirDateRegex = regexp.MustCompile(`^\d{4}(-\d{2}(-\d{2})?)?$`)

func isValidFHIRDate(s string) bool {
	if !fhirDateRegex.MatchString(s) {
		return false
	}
	switch len(s) {
	case 4:
		_, err := time.Parse("2006", s)
		return err == nil
	case 7:
		_, err := time.Parse("2006-01", s)
		return err == nil
	case 10:
		_, err := time.Parse("2006-01-02", s)
		return err == nil
	default:
		return false
	}
}

func visitReferences(node any, visit func(string)) { visitReferencesDepth(node, visit, 0) }

func visitReferencesDepth(node any, visit func(string), depth int) {
	if depth > limits.MaxJSONDepth {
		return
	}
	switch v := node.(type) {
	case map[string]any:
		if ref, ok := v["reference"].(string); ok {
			visit(ref)
		}
		for _, child := range v {
			visitReferencesDepth(child, visit, depth+1)
		}
	case []any:
		for _, child := range v {
			visitReferencesDepth(child, visit, depth+1)
		}
	}
}
