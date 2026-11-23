// Package validation implements FHIR R4 resource and Bundle conformance checking
// against the six Kenya Digital Health Agency (DHA) Implementation Guides.
package validation

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/kenya-fhir/kenya-fhir/profiles"
	"github.com/kenya-fhir/kenya-fhir/terminology"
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
	Valid         bool                 `json:"valid"`
	Guide         profiles.GuideID     `json:"guide"`
	GuideVersion  string               `json:"guide_version"`
	GuideStatus   profiles.PublicationStatus `json:"guide_status"`
	BuildMaturity profiles.BuildMaturity `json:"build_maturity"`
	ProfileURL    string               `json:"profile_url,omitempty"`
	Issues        []Issue              `json:"issues"`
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

// Validator validates FHIR R4 resources and Bundles against all six Kenya DHA guides.
type Validator struct {
	profiles    *profiles.Registry
	terminology *terminology.Registry
}

// NewValidator creates a Validator backed by profile and terminology registries.
func NewValidator(profReg *profiles.Registry, termReg *terminology.Registry) *Validator {
	if profReg == nil {
		profReg = profiles.NewRegistry()
	}
	if termReg == nil {
		termReg = terminology.NewRegistry()
	}
	return &Validator{
		profiles:    profReg,
		terminology: termReg,
	}
}

var (
	fhirDateRegex     = regexp.MustCompile(`^\d{4}(-\d{2}(-\d{2})?)?$`)
	fhirDateTimeRegex = regexp.MustCompile(`^\d{4}(-\d{2}(-\d{2}(T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2}))?)?)?$`)
	fhirRefRegex      = regexp.MustCompile(`^([A-Za-z]+/[A-Za-z0-9\-\.]{1,64}|urn:uuid:[0-9a-fA-F\-]+|https?://.+)$`)
)

// ValidateResource checks a FHIR resource map against the resolved Kenya DHA profile.
func (v *Validator) ValidateResource(guide profiles.GuideID, version, profileHint string, resource map[string]any) ValidationResult {
	res := ValidationResult{
		Valid: true,
		Guide: guide,
	}

	if resource == nil {
		res.Valid = false
		res.Issues = append(res.Issues, Issue{Severity: SeverityError, Code: "EMPTY_RESOURCE", Message: "resource is nil"})
		return res
	}

	resType, _ := resource["resourceType"].(string)
	if resType == "" {
		res.Valid = false
		res.Issues = append(res.Issues, Issue{Severity: SeverityError, Code: "MISSING_RESOURCE_TYPE", Path: "resourceType", Message: "FHIR resource must declare resourceType"})
		return res
	}

	hint := profileHint
	if hint == "" {
		if meta, ok := resource["meta"].(map[string]any); ok {
			if profs, ok := meta["profile"].([]any); ok && len(profs) > 0 {
				hint, _ = profs[0].(string)
			}
		}
	}
	if hint == "" {
		hint = resType
	}

	prof, desc, err := v.profiles.ResolveProfile(guide, version, hint)
	if desc != nil {
		res.GuideVersion = desc.Version
		res.GuideStatus = desc.Status
		res.BuildMaturity = desc.BuildMaturity
		if desc.Status == profiles.StatusDraft {
			res.Issues = append(res.Issues, Issue{
				Severity: SeverityWarning,
				Code:     "DRAFT_IG_VERSION",
				Message:  fmt.Sprintf("Guide %q (%s v%s) has publication status=draft; validate exchange contracts before production use", desc.ID, desc.PackageName, desc.Version),
			})
		}
		if desc.NotForPublication {
			res.Issues = append(res.Issues, Issue{
				Severity: SeverityInfo,
				Code:     "CI_BUILD_NOTICE",
				Message:  fmt.Sprintf("Official package %s declares notForPublication=true (%s)", desc.PackageName, desc.ManifestURLField),
			})
		}
	}
	if err != nil {
		res.Valid = false
		res.Issues = append(res.Issues, Issue{
			Severity: SeverityError,
			Code:     "PROFILE_RESOLUTION_ERROR",
			Message:  err.Error(),
		})
		return res
	}

	res.ProfileURL = prof.CanonicalURL
	if prof.ResourceType != "" && resType != prof.ResourceType {
		res.Issues = append(res.Issues, Issue{
			Severity: SeverityError,
			Code:     "RESOURCE_TYPE_MISMATCH",
			Path:     "resourceType",
			Message:  fmt.Sprintf("expected resourceType %q for profile %q, got %q", prof.ResourceType, prof.ID, resType),
		})
	}

	// Check meta.profile declaration
	if prof.CanonicalURL != "" && !hasMetaProfile(resource, prof.CanonicalURL) {
		sev := SeverityWarning
		if el, ok := prof.Elements[resType+".meta.profile"]; ok && el.Min > 0 {
			sev = SeverityError
		}
		res.Issues = append(res.Issues, Issue{
			Severity: sev,
			Code:     "META_PROFILE_MISSING",
			Path:     resType + ".meta.profile",
			Message:  fmt.Sprintf("meta.profile should include %q", prof.CanonicalURL),
		})
	}

	// Enforce element constraints (min/max cardinality, types, ValueSet bindings)
	// scoped to each parent element instance so repeating parents (e.g. Patient.name[])
	// evaluate child cardinalities like name.family (max=1) independently per item.
	for path, constraint := range prof.Elements {
		if path == resType {
			continue
		}
		rel := strings.TrimPrefix(path, resType+".")
		parts := strings.Split(rel, ".")
		var parentNodes []map[string]any
		if len(parts) == 1 {
			parentNodes = []map[string]any{resource}
		} else {
			parentNodes = extractParentNodes(resource, parts[:len(parts)-1])
		}
		leaf := parts[len(parts)-1]

		for _, parent := range parentNodes {
			vals := extractChildValues(parent, leaf)
			nonEmpty := countNonEmptyValues(vals)
			if constraint.Min > 0 && nonEmpty < constraint.Min {
				res.Issues = append(res.Issues, Issue{
					Severity: SeverityError,
					Code:     "REQUIRED_FIELD_MISSING",
					Path:     path,
					Message:  fmt.Sprintf("mandatory element %s (min=%d) is missing or empty", path, constraint.Min),
				})
				continue
			}
			if constraint.Max == "1" && len(vals) > 1 {
				res.Issues = append(res.Issues, Issue{
					Severity: SeverityError,
					Code:     "MAX_CARDINALITY_EXCEEDED",
					Path:     path,
					Message:  fmt.Sprintf("element %s exceeds max=1 cardinality (got %d)", path, len(vals)),
				})
			}
			for _, val := range vals {
				v.validateElementValue(path, val, constraint, &res.Issues)
			}
		}
	}

	// Enforce slice integrity (e.g., Patient.identifier slices must have a value when system is set)
	if resType == "Patient" {
		if ids, ok := resource["identifier"].([]any); ok {
			for idx, item := range ids {
				if im, ok := item.(map[string]any); ok {
					val, _ := im["value"].(string)
					if strings.TrimSpace(val) == "" {
						res.Issues = append(res.Issues, Issue{
							Severity: SeverityError,
							Code:     "IDENTIFIER_VALUE_MISSING",
							Path:     fmt.Sprintf("Patient.identifier[%d].value", idx),
							Message:  "identifier entry must include non-empty value",
						})
					}
					if sys, _ := im["system"].(string); sys == "" {
						res.Issues = append(res.Issues, Issue{
							Severity: SeverityWarning,
							Code:     "IDENTIFIER_SYSTEM_MISSING",
							Path:     fmt.Sprintf("Patient.identifier[%d].system", idx),
							Message:  "identifier should specify an official Kenya DHA identifier system URI",
						})
					}
				}
			}
		}
		// FHIRPath pat-1: Patient.contact SHALL at least contain a contact's details or a reference to an organization
		if contacts, ok := resource["contact"].([]any); ok {
			for idx, c := range contacts {
				if cm, ok := c.(map[string]any); ok {
					if cm["name"] == nil && cm["telecom"] == nil && cm["address"] == nil && cm["organization"] == nil {
						res.Issues = append(res.Issues, Issue{
							Severity: SeverityError,
							Code:     "INVARIANT_PAT_1",
							Path:     fmt.Sprintf("Patient.contact[%d]", idx),
							Message:  "FHIRPath pat-1 failed: contact must contain name, telecom, address, or organization",
						})
					}
				}
			}
		}
	}

	for _, iss := range res.Issues {
		if iss.Severity == SeverityError {
			res.Valid = false
			break
		}
	}
	return res
}

func (v *Validator) validateElementValue(path string, val any, c profiles.ElementConstraint, issues *[]Issue) {
	for _, t := range c.Types {
		switch t {
		case "date":
			s := fmt.Sprint(val)
			if !isValidFHIRDate(s) {
				*issues = append(*issues, Issue{
					Severity: SeverityError,
					Code:     "INVALID_DATE_FORMAT",
					Path:     path,
					Message:  fmt.Sprintf("invalid FHIR date %q (expected valid YYYY, YYYY-MM, or YYYY-MM-DD)", s),
				})
			}
		case "dateTime":
			s := fmt.Sprint(val)
			if !fhirDateTimeRegex.MatchString(s) {
				*issues = append(*issues, Issue{
					Severity: SeverityError,
					Code:     "INVALID_DATETIME_FORMAT",
					Path:     path,
					Message:  fmt.Sprintf("invalid FHIR dateTime %q", s),
				})
			}
		case "Reference":
			if m, ok := val.(map[string]any); ok {
				ref, _ := m["reference"].(string)
				if ref == "" && m["identifier"] == nil && m["display"] == nil {
					*issues = append(*issues, Issue{
						Severity: SeverityError,
						Code:     "INVALID_REFERENCE",
						Path:     path,
						Message:  "Reference must include reference, identifier, or display",
					})
				} else if ref != "" && !fhirRefRegex.MatchString(ref) {
					*issues = append(*issues, Issue{
						Severity: SeverityError,
						Code:     "INVALID_REFERENCE_FORMAT",
						Path:     path + ".reference",
						Message:  fmt.Sprintf("malformed Reference.reference %q", ref),
					})
				}
			} else {
				*issues = append(*issues, Issue{
					Severity: SeverityError,
					Code:     "INVALID_TYPE",
					Path:     path,
					Message:  "expected FHIR Reference object",
				})
			}
		}
	}

	if c.BindingValueSet != "" {
		code := extractBoundCode(val)
		if code != "" {
			ok, known := v.terminology.ValidateCodeInValueSet(c.BindingValueSet, code)
			if known && !ok {
				sev := SeverityWarning
				if c.BindingStrength == "required" {
					sev = SeverityError
				}
				*issues = append(*issues, Issue{
					Severity: sev,
					Code:     "TERMINOLOGY_BINDING_ERROR",
					Path:     path,
					Message:  fmt.Sprintf("code %q is not valid in bound ValueSet %s (strength=%s)", code, c.BindingValueSet, c.BindingStrength),
				})
			}
		}
	}
}

// ValidateBundle validates a FHIR R4 Bundle (transaction, document, message, collection) and all entries.
func (v *Validator) ValidateBundle(guide profiles.GuideID, version string, bundle map[string]any) ValidationResult {
	res := ValidationResult{
		Valid: true,
		Guide: guide,
	}
	if bundle == nil || bundle["resourceType"] != "Bundle" {
		res.Valid = false
		res.Issues = append(res.Issues, Issue{Severity: SeverityError, Code: "NOT_A_BUNDLE", Message: "expected resourceType=Bundle"})
		return res
	}
	bType, _ := bundle["type"].(string)
	if bType == "" {
		res.Valid = false
		res.Issues = append(res.Issues, Issue{Severity: SeverityError, Code: "BUNDLE_TYPE_MISSING", Path: "Bundle.type", Message: "Bundle.type is required"})
		return res
	}
	if !validBundleTypes[bType] {
		res.Valid = false
		res.Issues = append(res.Issues, Issue{
			Severity: SeverityError,
			Code:     "INVALID_BUNDLE_TYPE",
			Path:     "Bundle.type",
			Message:  fmt.Sprintf("invalid Bundle.type %q", bType),
		})
		return res
	}

	entries, _ := bundle["entry"].([]any)
	if len(entries) == 0 {
		res.Issues = append(res.Issues, Issue{Severity: SeverityWarning, Code: "EMPTY_BUNDLE", Path: "Bundle.entry", Message: "Bundle contains no entries"})
	}

	if bType == "document" && len(entries) > 0 {
		if first, ok := entries[0].(map[string]any); ok {
			if r, ok := first["resource"].(map[string]any); ok {
				if r["resourceType"] != "Composition" {
					res.Issues = append(res.Issues, Issue{
						Severity: SeverityError,
						Code:     "DOCUMENT_COMPOSITION_REQUIRED",
						Path:     "Bundle.entry[0].resource",
						Message:  "FHIR document Bundle must start with a Composition resource",
					})
				}
			}
		}
	}
	if bType == "message" && len(entries) > 0 {
		if first, ok := entries[0].(map[string]any); ok {
			if r, ok := first["resource"].(map[string]any); ok {
				if r["resourceType"] != "MessageHeader" {
					res.Issues = append(res.Issues, Issue{
						Severity: SeverityError,
						Code:     "MESSAGE_HEADER_REQUIRED",
						Path:     "Bundle.entry[0].resource",
						Message:  "FHIR message Bundle must start with a MessageHeader resource",
					})
				}
			}
		}
	}

	// Collect available internal resource IDs and fullUrls for intra-bundle reference checking
	availableTargets := make(map[string]bool)
	for _, rawEntry := range entries {
		em, ok := rawEntry.(map[string]any)
		if !ok {
			continue
		}
		if fullURL, ok := em["fullUrl"].(string); ok && fullURL != "" {
			availableTargets[fullURL] = true
		}
		if r, ok := em["resource"].(map[string]any); ok {
			rt, _ := r["resourceType"].(string)
			id, _ := r["id"].(string)
			if rt != "" && id != "" {
				availableTargets[rt+"/"+id] = true
			}
		}
	}

	for idx, rawEntry := range entries {
		em, ok := rawEntry.(map[string]any)
		if !ok {
			continue
		}
		if bType == "transaction" || bType == "batch" {
			req, _ := em["request"].(map[string]any)
			if req == nil || req["method"] == nil || req["url"] == nil {
				res.Issues = append(res.Issues, Issue{
					Severity: SeverityError,
					Code:     "BUNDLE_REQUEST_MISSING",
					Path:     fmt.Sprintf("Bundle.entry[%d].request", idx),
					Message:  fmt.Sprintf("%s Bundle entry must specify request.method and request.url", bType),
				})
			}
		}
		r, ok := em["resource"].(map[string]any)
		if !ok {
			res.Issues = append(res.Issues, Issue{
				Severity: SeverityError,
				Code:     "BUNDLE_RESOURCE_MISSING",
				Path:     fmt.Sprintf("Bundle.entry[%d].resource", idx),
				Message:  "Bundle entry missing resource payload",
			})
			continue
		}
		entryRes := v.ValidateResource(guide, version, "", r)
		if desc := entryRes.GuideVersion; desc != "" && res.GuideVersion == "" {
			res.GuideVersion = entryRes.GuideVersion
			res.GuideStatus = entryRes.GuideStatus
			res.BuildMaturity = entryRes.BuildMaturity
		}
		for _, iss := range entryRes.Issues {
			// Avoid duplicating guide-level CI/draft warnings for every bundle entry
			if iss.Code == "DRAFT_IG_VERSION" || iss.Code == "CI_BUILD_NOTICE" {
				continue
			}
			if iss.Path != "" {
				iss.Path = fmt.Sprintf("Bundle.entry[%d].resource.%s", idx, iss.Path)
			}
			res.Issues = append(res.Issues, iss)
		}

		// Check urn:uuid intra-bundle references
		for _, ref := range collectReferences(r) {
			if strings.HasPrefix(ref, "urn:uuid:") && !availableTargets[ref] {
				res.Issues = append(res.Issues, Issue{
					Severity: SeverityError,
					Code:     "UNRESOLVED_BUNDLE_REFERENCE",
					Path:     fmt.Sprintf("Bundle.entry[%d].resource", idx),
					Message:  fmt.Sprintf("internal reference %q does not match any entry fullUrl in Bundle", ref),
				})
			}
		}
	}

	for _, iss := range res.Issues {
		if iss.Severity == SeverityError {
			res.Valid = false
			break
		}
	}
	return res
}

// ToOperationOutcome converts a ValidationResult into an HL7 FHIR R4 OperationOutcome resource.
func ToOperationOutcome(res ValidationResult) map[string]any {
	issues := make([]any, 0, len(res.Issues))
	for _, iss := range res.Issues {
		entry := map[string]any{
			"severity": string(iss.Severity),
			"code":     "processing",
			"diagnostics": fmt.Sprintf("[%s] %s", iss.Code, iss.Message),
		}
		if iss.Path != "" {
			entry["expression"] = []any{iss.Path}
		}
		issues = append(issues, entry)
	}
	if len(issues) == 0 {
		issues = append(issues, map[string]any{
			"severity":    "information",
			"code":        "informational",
			"diagnostics": "Validation succeeded with 0 issues",
		})
	}
	return map[string]any{
		"resourceType": "OperationOutcome",
		"issue":        issues,
	}
}

func hasMetaProfile(resource map[string]any, canonicalURL string) bool {
	meta, ok := resource["meta"].(map[string]any)
	if !ok {
		return false
	}
	profs, ok := meta["profile"].([]any)
	if !ok {
		return false
	}
	for _, p := range profs {
		if s, ok := p.(string); ok && strings.Split(s, "|")[0] == canonicalURL {
			return true
		}
	}
	return false
}

func extractBoundCode(val any) string {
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
	}
	return ""
}

var validBundleTypes = map[string]bool{
	"document":             true,
	"message":              true,
	"transaction":          true,
	"transaction-response": true,
	"batch":                true,
	"batch-response":       true,
	"history":              true,
	"searchset":            true,
	"collection":           true,
}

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

func extractParentNodes(root map[string]any, parts []string) []map[string]any {
	current := []map[string]any{root}
	for _, p := range parts {
		var next []map[string]any
		for _, node := range current {
			val, exists := node[p]
			if !exists || val == nil {
				continue
			}
			switch v := val.(type) {
			case map[string]any:
				next = append(next, v)
			case []any:
				for _, item := range v {
					if m, ok := item.(map[string]any); ok {
						next = append(next, m)
					}
				}
			}
		}
		current = next
		if len(current) == 0 {
			return nil
		}
	}
	return current
}

func extractChildValues(parent map[string]any, key string) []any {
	val, exists := parent[key]
	if !exists || val == nil {
		return nil
	}
	if arr, isArr := val.([]any); isArr {
		return arr
	}
	return []any{val}
}

func countNonEmptyValues(vals []any) int {
	n := 0
	for _, v := range vals {
		if v == nil {
			continue
		}
		if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
			continue
		}
		n++
	}
	return n
}

func collectReferences(node any) []string {
	var refs []string
	switch v := node.(type) {
	case map[string]any:
		if r, ok := v["reference"].(string); ok && r != "" {
			refs = append(refs, r)
		}
		for _, child := range v {
			refs = append(refs, collectReferences(child)...)
		}
	case []any:
		for _, item := range v {
			refs = append(refs, collectReferences(item)...)
		}
	}
	return refs
}
