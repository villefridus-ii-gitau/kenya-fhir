// Package validation implements FHIR R4 resource and Bundle conformance checking
// against the six Kenya Digital Health Agency (DHA) Implementation Guides.
package validation

import (
	"fmt"
 "context"
 "encoding/json"
 "sync"
 "os"
 fhir "github.com/gofhir/validator/v2/pkg/validator"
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
	DependencyMode string `json:"dependency_mode"`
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

// Validator applies the installed FHIR R4 packages locally. Each guide has its own
// terminology context because several guides publish different codes at the same URL.
type Validator struct {
	profiles *profiles.Registry
	packageCache string
	mu sync.Mutex
	local map[profiles.GuideID]*compiledPackage
}

type compiledPackage struct {
	archive *profiles.Archive
	load func() (*fhir.Validator, error)
}

// Only the six immutable build inputs are shared across adapters. A replacement
// archive lives as long as its registry's validator and replaces the previous one.
var published sync.Map

func NewValidator(reg *profiles.Registry, _ *terminology.Registry) *Validator {
	return NewValidatorWithPackageCache(reg,os.Getenv("KENYA_FHIR_PACKAGE_CACHE"))
}

// NewValidatorWithPackageCache uses the verified transitive HL7 packages in cache.
// An empty cache selects the R4 dependencies embedded by GoFHIR.
func NewValidatorWithPackageCache(reg *profiles.Registry, cache string) *Validator {
	if reg == nil { reg = profiles.NewRegistry() }
	return &Validator{profiles:reg,packageCache:cache, local: make(map[profiles.GuideID]*compiledPackage)}
}

func (v *Validator) compiled(desc *profiles.GuideDescriptor, a *profiles.Archive) *compiledPackage {
	create := func() *compiledPackage {
		return &compiledPackage{archive:a, load:sync.OnceValues(func() (*fhir.Validator,error) {
			cache := v.packageCache
			if cache!="" {
				if err:=profiles.CheckDependencies(cache,desc); err!=nil { return nil,err }
			} else { cache = os.DevNull }
			return fhir.New(fhir.WithPackageData(a.Bytes()), fhir.WithPackagePath(cache), fhir.WithUnresolvedPolicy(fhir.UnresolvedError))
		})}
	}
	id:=desc.ID
	if a.Embedded() && v.packageCache=="" {
		if cached, ok := published.Load(a); ok { return cached.(*compiledPackage) }
		p, _ := published.LoadOrStore(a, create())
		return p.(*compiledPackage)
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if p := v.local[id]; p != nil && p.archive == a { return p }
	v.local[id] = create()
	return v.local[id]
}

func (r *ValidationResult) fail(code, path, message string) {
	r.Valid = false
	r.Issues = append(r.Issues, Issue{Severity:SeverityError, Code:code, Path:path, Message:message})
}

// ValidateResource validates the resource and every profile it declares.
func (v *Validator) ValidateResource(guide profiles.GuideID, version, hint string, resource map[string]any) ValidationResult {
	return v.ValidateContext(context.Background(), guide, version, hint, resource)
}

// ValidateBundle validates a Bundle, including its entry resources.
func (v *Validator) ValidateBundle(guide profiles.GuideID, version string, bundle map[string]any) ValidationResult {
	if bundle["resourceType"] != "Bundle" {
		r := ValidationResult{Guide:guide}
		r.fail("NOT_A_BUNDLE","resourceType","expected a FHIR Bundle")
		return r
	}
	return v.ValidateContext(context.Background(), guide, version, "", bundle)
}

// ValidateContext honours caller cancellation and never downloads definitions or sends resource data.
func (v *Validator) ValidateContext(ctx context.Context, guide profiles.GuideID, version, hint string, resource map[string]any) ValidationResult {
	res := ValidationResult{Guide: guide, Valid:true, DependencyMode:"embedded-r4"}
	if v.packageCache!="" { res.DependencyMode="pinned-cache" }
	if resource == nil { res.fail("EMPTY_RESOURCE","","resource is nil"); return res }
	rt, _ := resource["resourceType"].(string)
	if rt == "" { res.fail("MISSING_RESOURCE_TYPE","resourceType","FHIR resource must declare resourceType"); return res }
	if err := ctx.Err(); err != nil { res.fail("VALIDATION_FAILED","",err.Error()); return res }
	desc, err := v.profiles.ResolveGuide(string(guide))
	if err != nil { res.fail("PROFILE_RESOLUTION_ERROR","",err.Error()); return res }
	res.Guide, res.GuideVersion, res.GuideStatus, res.BuildMaturity = desc.ID, desc.Version, desc.Status, desc.BuildMaturity
	if version != "" && version != desc.Version { res.fail("PROFILE_RESOLUTION_ERROR","","requested guide version is not installed"); return res }
	if desc.Status == profiles.StatusDraft { res.Issues = append(res.Issues, Issue{Severity:SeverityWarning, Code:"DRAFT_IG_VERSION", Message:"The selected implementation guide has draft status."}) }
	if desc.NotForPublication { res.Issues = append(res.Issues, Issue{Severity:SeverityInfo, Code:"CI_BUILD_NOTICE", Message:"The published package declares notForPublication."}) }

	meta, _ := resource["meta"].(map[string]any)
	if hint == "" {
		switch p := meta["profile"].(type) {
		case []any:
			if len(p)>0 { hint,_ = p[0].(string) }
		case []string:
			if len(p)>0 { hint=p[0] }
		}
	}
	if hint == "" && rt != "Bundle" { hint = rt }
	var options []fhir.ValidateOption
	if hint != "" {
		p, _, err := v.profiles.ResolveProfile(desc.ID, desc.Version, hint)
		if err != nil { res.fail("PROFILE_RESOLUTION_ERROR","meta.profile",err.Error()); return res }
		if p.ResourceType != rt { res.fail("RESOURCE_TYPE_MISMATCH","resourceType","resource type differs from the selected profile"); return res }
		res.ProfileURL = p.CanonicalURL
		// meta.profile is validated by the engine already.
		if !declaresProfile(meta["profile"],p.CanonicalURL,p.Version) {
			options = append(options,fhir.ValidateWithCanonicalProfile(p.CanonicalURL+"|"+p.Version))
		}
	}
	archive := v.profiles.Archive(desc.ID)
	if archive == nil { res.fail("PACKAGE_UNAVAILABLE","","no FHIR package is installed for the selected guide"); return res }
	compiled, err := v.compiled(desc,archive).load()
	if err != nil { res.fail("PACKAGE_UNAVAILABLE","",err.Error()); return res }
	raw, err := json.Marshal(resource)
	if err != nil { res.fail("INVALID_JSON","",err.Error()); return res }
	out, err := compiled.Validate(ctx,raw,options...)
	if err != nil { res.fail("VALIDATION_FAILED","",err.Error()); return res }
	for _, iss := range out.Issues {
		sev := Severity(iss.Severity)
		code := iss.MessageID
		if code == "" { code = string(iss.Code) }
		path := strings.Join(iss.Expression,", ")
		switch code {
		case "CARDINALITY_MIN": code = "REQUIRED_FIELD_MISSING"
		case "CARDINALITY_MAX": code = "MAX_CARDINALITY_EXCEEDED"
		case "BINDING_REQUIRED", "BINDING_REQUIRED_NO_CODE", "BINDING_REQUIRED_NO_CODING": code = "TERMINOLOGY_BINDING_ERROR"
		case "PROFILE_NOT_FOUND", "HOLDER_PROFILE_NOT_FOUND": sev = SeverityError
		}
		if sev == "fatal" || sev == SeverityError { sev = SeverityError; res.Valid = false }
		res.Issues = append(res.Issues, Issue{Severity:sev, Code:code, Path:path, Message:iss.Diagnostics})
	}
	if rt == "Patient" {
		if names, ok := resource["name"].([]any); ok {
			for i, raw := range names { name,_ := raw.(map[string]any); if f,ok:=name["family"].(string); ok && strings.TrimSpace(f)=="" { res.fail("REQUIRED_FIELD_MISSING",fmt.Sprintf("Patient.name[%d].family",i),"family name is empty") } }
		}
		if date, ok := resource["birthDate"].(string); ok && !isValidFHIRDate(date) {
			res.fail("INVALID_DATE_FORMAT","Patient.birthDate","birthDate must be a valid FHIR calendar date")
		}
	}
	if rt == "Bundle" { v.checkEntries(ctx, &res, resource) }
	return res
}

func (v *Validator) checkEntries(ctx context.Context, res *ValidationResult, bundle map[string]any) {
	entries, _ := bundle["entry"].([]any)
	targets := make(map[string]bool,len(entries))
	for _, raw := range entries {
		entry, _ := raw.(map[string]any)
		if s, ok := entry["fullUrl"].(string); ok { targets[s] = true }
	}
	for i, raw := range entries {
		entry, _ := raw.(map[string]any)
		resource, _ := entry["resource"].(map[string]any)
		if resource == nil { continue }
		path := fmt.Sprintf("Bundle.entry[%d].resource",i)
		// GoFHIR checks declared entry profiles in their Bundle context. Apply the
		// guide's default profile as well when an entry omits its declaration.
		meta, _ := resource["meta"].(map[string]any)
		rt, _ := resource["resourceType"].(string)
		if meta["profile"] == nil && rt != "" && rt != "Bundle" {
			if p,_,err:=v.profiles.ResolveProfile(res.Guide,res.GuideVersion,rt); err==nil {
				child:=v.ValidateContext(ctx,res.Guide,res.GuideVersion,p.ID,resource)
				for _,iss:=range child.Issues { if iss.Severity==SeverityError { res.fail(iss.Code,path+"."+iss.Path,iss.Message) } }
			}
		}
		for _, ref := range collectReferences(resource) {
			if strings.HasPrefix(ref,"urn:uuid:") && !targets[ref] { res.fail("UNRESOLVED_BUNDLE_REFERENCE",path,"internal reference has no matching Bundle entry") }
		}
	}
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

func declaresProfile(value any, url, version string) bool {
	match := func(s string) bool { return s==url || s==url+"|"+version }
	switch list:=value.(type) {
	case []any: for _,item:=range list { if s,ok:=item.(string); ok && match(s) { return true } }
	case []string: for _,s:=range list { if match(s) { return true } }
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
