// Package engine provides the core FHIRAdapter orchestrating Mode A (pure
// in-memory/JSON bidirectional transformation, validation, Bundle composition,
// StructureMap export, and guide upgrade impact analysis) and Mode B (managed
// ingestion via sources.Connector and HIE/SHA submission via exchange.Client).
package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/villefridus-ii-gitau/kenya-fhir/exchange"
	"github.com/villefridus-ii-gitau/kenya-fhir/internal/jsonutil"
	"github.com/villefridus-ii-gitau/kenya-fhir/internal/limits"
	"github.com/villefridus-ii-gitau/kenya-fhir/internal/suggest"
	"github.com/villefridus-ii-gitau/kenya-fhir/mapping"
	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
	"github.com/villefridus-ii-gitau/kenya-fhir/sources"
	"github.com/villefridus-ii-gitau/kenya-fhir/terminology"
	"github.com/villefridus-ii-gitau/kenya-fhir/validation"
)

// Config configures a FHIRAdapter instance.
// Mode A requires only Guide/Version/Mappings; Mode B optionally adds SourceConnector and ExchangeClient.
type Config struct {
	Guide            profiles.GuideID
	Version          string
	MappingsDir      string
	PackageCache     string // Optional verified HL7 dependency cache.
	StrictValidation bool
	SourceConnector  sources.Connector
	ExchangeClient   *exchange.Client
}

// TransformResult holds the generated FHIR resource, formatted JSON, and validation outcome.
type TransformResult struct {
	Resource   map[string]any              `json:"resource"`
	JSON       []byte                      `json:"-"`
	Validation validation.ValidationResult `json:"validation"`
}

// BundleOptions configures FHIR Bundle composition.
type BundleOptions struct {
	Type        string // transaction, document, message, collection, batch
	BundleID    string
	UseUUIDs    bool
	FullURLBase string // Absolute FHIR endpoint for logical fullUrls when UseUUIDs is false.
	Timestamp   string
	ResolveRefs bool
}

// FHIR R4 Bundle types accepted by ComposeBundle. Rejecting unknown values
// early prevents a misspelled type from silently producing an invalid Bundle.
var validBundleTypes = []string{
	"transaction", "transaction-response", "batch", "batch-response",
	"document", "message", "collection", "history", "searchset",
}

// Request methods supported for transaction/batch Bundle entries.
var validBundleMethods = []string{"POST", "PUT"}

var (
	resourceTypePattern = regexp.MustCompile(`^[A-Z][A-Za-z0-9]{0,63}$`)
	resourceIDPattern   = regexp.MustCompile(`^[A-Za-z0-9.-]{1,64}$`)
)

// BundleItem defines a source record or pre-built FHIR resource to include in a Bundle.
// Supply either Resource, MappingName (a previously registered mapping), or
// Mapping (an inline YAML/JSON mapping) together with Record.
type BundleItem struct {
	MappingName string
	Mapping     []byte // Inline YAML/JSON mapping; avoids registering it on the adapter.
	Record      map[string]any
	Resource    map[string]any
	Method      string // POST or PUT for transaction/batch
}

// UnmarshalJSON accepts both the Go field spellings ("MappingName", "Record")
// and the snake_case spellings used by the HTTP API ("mapping_name",
// "record"), and rejects every other key with a suggestion. Without this, a
// snake_case bundle item would silently decode to an empty item.
func (b *BundleItem) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		return err
	}
	known := map[string]string{
		"mappingname": "MappingName", "mapping_name": "MappingName",
		"mapping":  "Mapping",
		"record":   "Record",
		"resource": "Resource",
		"method":   "Method",
	}
	names := []string{"MappingName", "mapping_name", "Mapping", "Record", "Resource", "Method"}
	decodeInto := func(msg json.RawMessage, dst any) error {
		d := json.NewDecoder(bytes.NewReader(msg))
		d.UseNumber()
		return d.Decode(dst)
	}
	for key, msg := range raw {
		field, ok := known[strings.ToLower(key)]
		if !ok {
			return fmt.Errorf("json: unknown field %q%s", key, suggest.Hint(key, names))
		}
		var err error
		switch field {
		case "MappingName":
			err = decodeInto(msg, &b.MappingName)
		case "Mapping":
			err = decodeInto(msg, &b.Mapping)
		case "Record":
			err = decodeInto(msg, &b.Record)
		case "Resource":
			err = decodeInto(msg, &b.Resource)
		case "Method":
			err = decodeInto(msg, &b.Method)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", field, err)
		}
	}
	return nil
}

// UpgradeImpact flags a mapping whose target paths or constraints are affected by a new IG profile version.
type UpgradeImpact struct {
	MappingName string                   `json:"mapping_name"`
	ProfileID   string                   `json:"profile_id"`
	Changes     []profiles.ProfileChange `json:"changes"`
}

// FHIRAdapter is the primary entry point for Mode A (pure transformation) and Mode B (managed integration).
type FHIRAdapter struct {
	cfg         Config
	profiles    *profiles.Registry
	terminology *terminology.Registry
	mapper      *mapping.Engine
	validator   *validation.Validator
}

// NewAdapter constructs a FHIRAdapter for a given Kenya DHA guide and optional mappings directory.
func NewAdapter(cfg Config) (*FHIRAdapter, error) {
	if cfg.Guide == "" {
		cfg.Guide = profiles.GuideCore
	}
	// An interface holding a typed nil pointer is not equal to nil, but would
	// panic the first time Mode B called through it. Normalize it up front.
	if sources.IsNilConnector(cfg.SourceConnector) {
		cfg.SourceConnector = nil
	}
	profReg := profiles.NewRegistry()
	desc, err := profReg.ResolveGuide(string(cfg.Guide))
	if err != nil {
		return nil, err
	}
	cfg.Guide = desc.ID
	if cfg.Version != "" && profiles.NormalizeVersion(cfg.Version) != desc.Version {
		return nil, fmt.Errorf("guide version %q is not installed (installed version: %q)", cfg.Version, desc.Version)
	}
	cfg.Version = profiles.NormalizeVersion(cfg.Version)
	termReg := terminology.NewRegistry()
	mapper := mapping.NewEngine(profReg, termReg)
	mapper.SetDefaultGuide(desc.ID)
	if cfg.PackageCache == "" {
		cfg.PackageCache = os.Getenv("KENYA_FHIR_PACKAGE_CACHE")
	}
	validator := validation.NewValidatorWithPackageCache(profReg, cfg.PackageCache, termReg)

	if cfg.MappingsDir != "" {
		if err := mapper.LoadDir(cfg.MappingsDir); err != nil {
			return nil, err
		}
	}

	return &FHIRAdapter{
		cfg:         cfg,
		profiles:    profReg,
		terminology: termReg,
		mapper:      mapper,
		validator:   validator,
	}, nil
}

// ready reports whether the adapter was built by NewAdapter. Guarding against
// the zero value turns a nil-pointer panic into an actionable error.
func (a *FHIRAdapter) ready() error {
	if a == nil || a.mapper == nil || a.validator == nil || a.profiles == nil {
		return fmt.Errorf("adapter is not initialized; create it with NewAdapter")
	}
	return nil
}

// Profiles returns the underlying DHA profile registry.
func (a *FHIRAdapter) Profiles() *profiles.Registry {
	if a == nil {
		return nil
	}
	return a.profiles
}

// Terminology returns the underlying terminology registry.
func (a *FHIRAdapter) Terminology() *terminology.Registry {
	if a == nil {
		return nil
	}
	return a.terminology
}

// Mapper returns the underlying declarative mapping engine.
func (a *FHIRAdapter) Mapper() *mapping.Engine {
	if a == nil {
		return nil
	}
	return a.mapper
}

// Validator returns the conformance validator.
func (a *FHIRAdapter) Validator() *validation.Validator {
	if a == nil {
		return nil
	}
	return a.validator
}

// SourceConnector returns the configured Mode B SourceConnector, or nil in Mode A.
func (a *FHIRAdapter) SourceConnector() sources.Connector {
	if a == nil {
		return nil
	}
	return a.cfg.SourceConnector
}

// RegisterMapping registers a mapping specification from YAML or JSON bytes.
func (a *FHIRAdapter) RegisterMapping(raw []byte) (*mapping.MappingSpec, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	spec, err := mapping.ParseMapping(raw)
	if err != nil {
		return nil, err
	}
	a.mapper.RegisterSpec(spec)
	return spec, nil
}

// ToFHIR executes Mode A transformation from an arbitrary application record to a validated FHIR R4 resource.
func (a *FHIRAdapter) ToFHIR(mappingName string, record map[string]any) (*TransformResult, error) {
	return a.ToFHIRContext(context.Background(), mappingName, record)
}

// ToFHIRContext transforms and validates a record within the caller's context.
func (a *FHIRAdapter) ToFHIRContext(ctx context.Context, mappingName string, record map[string]any) (*TransformResult, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	spec, err := a.mappingSpec(mappingName)
	if err != nil {
		return nil, err
	}
	return a.transformSpec(ctx, spec, record)
}

func (a *FHIRAdapter) mappingSpec(name string) (*mapping.MappingSpec, error) {
	spec, ok := a.mapper.GetSpec(name)
	if !ok {
		return nil, mapping.MissingMappingError(name, a.mapper.Names())
	}
	return spec, nil
}

func (a *FHIRAdapter) transformSpec(ctx context.Context, spec *mapping.MappingSpec, record map[string]any) (*TransformResult, error) {
	result, err := a.transformRecord(ctx, spec, record)
	if err != nil {
		return result, err
	}
	result.JSON, err = json.MarshalIndent(result.Resource, "", "  ")
	if err != nil {
		return nil, err
	}
	return result, nil
}

// transformRecord maps and validates the same revision without formatting JSON.
func (a *FHIRAdapter) transformRecord(ctx context.Context, spec *mapping.MappingSpec, record map[string]any) (*TransformResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if spec == nil {
		return nil, fmt.Errorf("mapping spec is nil")
	}
	res, err := a.mapper.Transform(spec, record)
	if err != nil {
		return nil, err
	}
	valRes := a.validateMapping(ctx, spec, res)
	result := &TransformResult{Resource: res, Validation: valRes}
	if a.cfg.StrictValidation && !valRes.Valid {
		return result, validationError(valRes)
	}
	return result, nil
}

// TransformSpec applies an already-parsed mapping with validation. The spec is
// read-only, so it can be shared across goroutines and reused across calls.
func (a *FHIRAdapter) TransformSpec(spec *mapping.MappingSpec, record map[string]any) (*TransformResult, error) {
	return a.TransformSpecContext(context.Background(), spec, record)
}

// TransformSpecContext is TransformSpec with caller cancellation.
func (a *FHIRAdapter) TransformSpecContext(ctx context.Context, spec *mapping.MappingSpec, record map[string]any) (*TransformResult, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	if spec == nil {
		return nil, fmt.Errorf("mapping spec is nil")
	}
	return a.transformSpec(ctx, spec, record)
}

// TransformInline transforms a record with an inline YAML/JSON mapping without
// registering that mapping on the adapter. It avoids a spec clone on every call
// and is safe for concurrent use.
func (a *FHIRAdapter) TransformInline(raw []byte, record map[string]any) (*TransformResult, error) {
	return a.TransformInlineContext(context.Background(), raw, record)
}

// TransformInlineContext is TransformInline with caller cancellation.
func (a *FHIRAdapter) TransformInlineContext(ctx context.Context, raw []byte, record map[string]any) (*TransformResult, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	spec, err := mapping.ParseMapping(raw)
	if err != nil {
		return nil, err
	}
	return a.transformSpec(ctx, spec, record)
}

// effectiveSpecGuide returns the guide a spec actually uses: the spec's own
// guide when it declares one, otherwise the adapter's configured guide.
func (a *FHIRAdapter) effectiveSpecGuide(spec *mapping.MappingSpec) profiles.GuideID {
	if spec != nil && strings.TrimSpace(string(spec.Guide)) != "" {
		if a != nil && a.profiles != nil {
			if desc, err := a.profiles.ResolveGuide(string(spec.Guide)); err == nil {
				return desc.ID
			}
		}
		return spec.Guide
	}
	if a == nil {
		return profiles.GuideCore
	}
	return a.cfg.Guide
}

func (a *FHIRAdapter) validateMapping(ctx context.Context, spec *mapping.MappingSpec, resource map[string]any) validation.ValidationResult {
	guide, version := a.cfg.Guide, a.cfg.Version
	if strings.TrimSpace(string(spec.Guide)) != "" && a.effectiveSpecGuide(spec) != guide {
		guide, version = spec.Guide, ""
	}
	if spec.Version != "" {
		version = spec.Version
	}
	return a.validator.ValidateContext(ctx, guide, version, spec.Profile, resource)
}

func validationError(result validation.ValidationResult) error {
	for _, issue := range result.Issues {
		if issue.Severity != validation.SeverityError {
			continue
		}
		message := issue.Message
		if issue.Code == "REQUIRED_FIELD_MISSING" {
			message = "mandatory field: " + message
		}
		return fmt.Errorf("strict validation failed with %d error(s): %s", result.ErrorCount(), message)
	}
	return fmt.Errorf("strict validation failed")
}

// FromFHIR converts an incoming FHIR R4 resource (map, []byte, or JSON string) back to the application's schema.
func (a *FHIRAdapter) FromFHIR(mappingName string, fhirInput any) (map[string]any, error) {
	return a.FromFHIRContext(context.Background(), mappingName, fhirInput, false)
}

// FromFHIRContext validates before reverse mapping when strict is requested by either the caller or the adapter.
func (a *FHIRAdapter) FromFHIRContext(ctx context.Context, mappingName string, fhirInput any, strict bool) (map[string]any, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	resMap, err := decodeFHIRInput(fhirInput)
	if err != nil {
		return nil, err
	}
	spec, ok := a.mapper.GetSpec(mappingName)
	if !ok {
		return nil, mapping.MissingMappingError(mappingName, a.mapper.Names())
	}
	return a.reverseSpec(ctx, spec, resMap, strict)
}

// FromFHIRSpec reverse-maps a FHIR resource with an already-parsed mapping.
func (a *FHIRAdapter) FromFHIRSpec(spec *mapping.MappingSpec, resource any) (map[string]any, error) {
	return a.FromFHIRSpecContext(context.Background(), spec, resource, false)
}

// FromFHIRSpecContext is FromFHIRSpec with caller cancellation and a strict
// validation override.
func (a *FHIRAdapter) FromFHIRSpecContext(ctx context.Context, spec *mapping.MappingSpec, resource any, strict bool) (map[string]any, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	if spec == nil {
		return nil, fmt.Errorf("mapping spec is nil")
	}
	resMap, err := decodeFHIRInput(resource)
	if err != nil {
		return nil, err
	}
	return a.reverseSpec(ctx, spec, resMap, strict)
}

// FromFHIRInline reverse-maps a FHIR resource with an inline YAML/JSON mapping
// without registering the mapping on the adapter.
func (a *FHIRAdapter) FromFHIRInline(raw []byte, resource any) (map[string]any, error) {
	return a.FromFHIRInlineContext(context.Background(), raw, resource, false)
}

// FromFHIRInlineContext is FromFHIRInline with caller cancellation and an
// explicit strict-validation override.
func (a *FHIRAdapter) FromFHIRInlineContext(ctx context.Context, raw []byte, resource any, strict bool) (map[string]any, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	resMap, err := decodeFHIRInput(resource)
	if err != nil {
		return nil, err
	}
	spec, err := mapping.ParseMapping(raw)
	if err != nil {
		return nil, err
	}
	return a.reverseSpec(ctx, spec, resMap, strict)
}

func decodeFHIRInput(fhirInput any) (map[string]any, error) {
	switch v := fhirInput.(type) {
	case map[string]any:
		return v, nil
	case []byte:
		var out map[string]any
		if err := jsonutil.Unmarshal(v, &out); err != nil {
			return nil, fmt.Errorf("parsing FHIR JSON: %w", err)
		}
		return out, nil
	case string:
		var out map[string]any
		if err := jsonutil.Decode(strings.NewReader(v), &out); err != nil {
			return nil, fmt.Errorf("parsing FHIR JSON: %w", err)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("unsupported FHIR input type %T", fhirInput)
	}
}

func (a *FHIRAdapter) reverseSpec(ctx context.Context, spec *mapping.MappingSpec, resMap map[string]any, strict bool) (map[string]any, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if spec == nil {
		return nil, fmt.Errorf("mapping spec is nil")
	}
	if strict || a.cfg.StrictValidation {
		result := a.validateMapping(ctx, spec, resMap)
		if !result.Valid {
			return nil, validationError(result)
		}
	}
	return a.mapper.ReverseTransform(spec, resMap)
}

// Validate validates a FHIR resource or Bundle against the adapter's configured guide.
func (a *FHIRAdapter) Validate(resource map[string]any, profileHint string) validation.ValidationResult {
	return a.ValidateForGuide(context.Background(), "", "", profileHint, resource)
}

// ValidateForGuide validates within ctx. An empty guide uses the adapter's
// guide. An empty version uses the adapter's version for that guide or the
// installed version for another guide.
func (a *FHIRAdapter) ValidateForGuide(ctx context.Context, guide profiles.GuideID, version, profileHint string, resource map[string]any) validation.ValidationResult {
	if err := a.ready(); err != nil {
		return validation.ValidationResult{Valid: false, Issues: []validation.Issue{{
			Severity: validation.SeverityError, Code: "ADAPTER_NOT_INITIALIZED", Message: err.Error(),
		}}}
	}
	if guide == "" {
		guide = a.cfg.Guide
	}
	if version == "" && guide == a.cfg.Guide {
		version = a.cfg.Version
	}
	return a.validator.ValidateContext(ctx, guide, version, profileHint, resource)
}

// ComposeBundle transforms a list of items, resolves intra-bundle references, builds a FHIR Bundle, and validates it.
func (a *FHIRAdapter) ComposeBundle(opts BundleOptions, items []BundleItem) (map[string]any, validation.ValidationResult, error) {
	return a.ComposeBundleContext(context.Background(), opts, items)
}

// ComposeBundleContext builds and validates a Bundle within the caller's context.
func (a *FHIRAdapter) ComposeBundleContext(ctx context.Context, opts BundleOptions, items []BundleItem) (map[string]any, validation.ValidationResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := a.ready(); err != nil {
		return nil, validation.ValidationResult{}, err
	}
	if opts.Type == "" {
		opts.Type = "transaction"
	}
	opts.Type = strings.ToLower(strings.TrimSpace(opts.Type))
	if !slices.Contains(validBundleTypes, opts.Type) {
		return nil, validation.ValidationResult{}, fmt.Errorf("invalid bundle type %q (allowed: %s)%s",
			opts.Type, strings.Join(validBundleTypes, ", "), suggest.Hint(opts.Type, validBundleTypes))
	}
	opts.Timestamp = strings.TrimSpace(opts.Timestamp)
	if opts.Timestamp == "" {
		opts.Timestamp = time.Now().UTC().Format(time.RFC3339)
	} else if _, err := time.Parse(time.RFC3339, opts.Timestamp); err != nil {
		return nil, validation.ValidationResult{}, fmt.Errorf("invalid bundle timestamp %q: %w", opts.Timestamp, err)
	}

	if len(items) == 0 {
		return nil, validation.ValidationResult{}, fmt.Errorf("at least one bundle item is required")
	}
	if opts.BundleID != "" && (!resourceIDPattern.MatchString(opts.BundleID) || opts.BundleID == "." || opts.BundleID == "..") {
		return nil, validation.ValidationResult{}, fmt.Errorf("invalid bundle id %q", opts.BundleID)
	}
	if opts.FullURLBase != "" {
		u, err := url.Parse(opts.FullURLBase)
		if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(opts.FullURLBase, "#") {
			return nil, validation.ValidationResult{}, fmt.Errorf("invalid fullUrl base")
		}
	}
	fullURLs := make([]string, len(items))
	built := make([]map[string]any, 0, len(items))
	fullURLByLogical := make(map[string]string)

	for idx, item := range items {
		if err := ctx.Err(); err != nil {
			return nil, validation.ValidationResult{}, err
		}
		if method := strings.ToUpper(strings.TrimSpace(item.Method)); method != "" && !slices.Contains(validBundleMethods, method) {
			return nil, validation.ValidationResult{}, fmt.Errorf("bundle item %d has invalid method %q (allowed: %s)%s",
				idx, item.Method, strings.Join(validBundleMethods, ", "), suggest.Hint(method, validBundleMethods))
		}
		specified := 0
		if item.Resource != nil {
			specified++
		}
		if len(item.Mapping) > 0 {
			specified++
		}
		if item.MappingName != "" {
			specified++
		}
		if specified > 1 {
			return nil, validation.ValidationResult{}, fmt.Errorf("bundle item %d must provide exactly one of Resource, Mapping or MappingName", idx)
		}

		var res map[string]any
		if item.Resource != nil {
			// Always clone: the bundle must not alias (and later rewrite)
			// the caller's resource map.
			raw, err := json.Marshal(item.Resource)
			if err != nil {
				return nil, validation.ValidationResult{}, fmt.Errorf("bundle item %d resource: %w", idx, err)
			}
			if err = jsonutil.Unmarshal(raw, &res); err != nil {
				return nil, validation.ValidationResult{}, fmt.Errorf("bundle item %d resource: %w", idx, err)
			}
		} else if specified == 1 {
			var spec *mapping.MappingSpec
			var err error
			if item.MappingName != "" {
				spec, err = a.mappingSpec(item.MappingName)
			} else {
				spec, err = mapping.ParseMapping(item.Mapping)
			}
			if err != nil {
				return nil, validation.ValidationResult{}, fmt.Errorf("bundle item %d mapping: %w", idx, err)
			}
			tr, err := a.transformRecord(ctx, spec, item.Record)
			if err != nil {
				return nil, validation.ValidationResult{}, fmt.Errorf("bundle item %d (%s): %w", idx, spec.Name, err)
			}
			res = tr.Resource
			// Validation can exit before checking JSON when a profile is missing.
			// Preserve the serialization error for an invalid mapped resource.
			if !tr.Validation.Valid {
				if _, err := json.Marshal(res); err != nil {
					return nil, validation.ValidationResult{}, fmt.Errorf("bundle item %d (%s): %w", idx, spec.Name, err)
				}
			}
		} else {
			return nil, validation.ValidationResult{}, fmt.Errorf("bundle item %d must provide Resource, Mapping or MappingName", idx)
		}
		rt, _ := res["resourceType"].(string)
		id, _ := res["id"].(string)
		if !resourceTypePattern.MatchString(rt) {
			return nil, validation.ValidationResult{}, fmt.Errorf("bundle item %d has invalid resourceType", idx)
		}
		if _, hasID := res["id"]; hasID && (!resourceIDPattern.MatchString(id) || id == "." || id == "..") {
			return nil, validation.ValidationResult{}, fmt.Errorf("bundle item %d has invalid resource id", idx)
		}
		var fullURL string
		if !opts.UseUUIDs && opts.FullURLBase != "" && rt != "" && id != "" {
			fullURL = strings.TrimRight(opts.FullURLBase, "/") + "/" + rt + "/" + id
		} else {
			fullURL = "urn:uuid:" + uuid.NewString()
		}
		for _, previous := range fullURLs[:idx] {
			if previous == fullURL {
				return nil, validation.ValidationResult{}, fmt.Errorf("bundle item %d duplicates fullUrl %q", idx, fullURL)
			}
		}
		fullURLs[idx] = fullURL
		if rt != "" && id != "" {
			logical := rt + "/" + id
			if _, exists := fullURLByLogical[logical]; exists && opts.ResolveRefs {
				return nil, validation.ValidationResult{}, fmt.Errorf("ambiguous %s reference at bundle item %d", rt, idx)
			}
			fullURLByLogical[logical] = fullURL
		}
		built = append(built, res)
	}

	if opts.ResolveRefs {
		for _, res := range built {
			rewriteReferences(res, fullURLByLogical)
		}
	}

	entries := make([]any, 0, len(built))
	for idx, res := range built {
		rt, _ := res["resourceType"].(string)
		id, _ := res["id"].(string)
		fullURL := fullURLs[idx]

		entry := map[string]any{
			"fullUrl":  fullURL,
			"resource": res,
		}
		if opts.Type == "transaction" || opts.Type == "batch" {
			method := strings.ToUpper(strings.TrimSpace(items[idx].Method))
			url := rt
			if method == "" {
				if id != "" {
					method = "PUT"
					url = rt + "/" + id
				} else {
					method = "POST"
				}
			}
			if method == "PUT" {
				if id == "" {
					return nil, validation.ValidationResult{}, fmt.Errorf("PUT bundle item %d requires id", idx)
				}
				url = rt + "/" + id
			}
			entry["request"] = map[string]any{
				"method": method,
				"url":    url,
			}
		}
		entries = append(entries, entry)
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"type":         opts.Type,
		"timestamp":    opts.Timestamp,
		"entry":        entries,
	}
	if opts.BundleID != "" {
		bundle["id"] = opts.BundleID
	}

	valRes := a.validator.ValidateContext(ctx, a.cfg.Guide, a.cfg.Version, "", bundle)
	return bundle, valRes, nil
}

// ExportStructureMap exports a registered mapping to an HL7 FHIR R4 StructureMap resource.
func (a *FHIRAdapter) ExportStructureMap(mappingName string) (map[string]any, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	spec, ok := a.mapper.GetSpec(mappingName)
	if !ok {
		return nil, mapping.MissingMappingError(mappingName, a.mapper.Names())
	}
	if strings.ContainsAny(spec.Name, " 	/") {
		return nil, fmt.Errorf("mapping name %q cannot be used as a StructureMap id/url", spec.Name)
	}
	hint := spec.Profile
	if hint == "" {
		hint = spec.Resource
	}
	prof, _, profErr := a.profiles.ResolveProfile(a.effectiveSpecGuide(spec), spec.Version, hint)
	if profErr != nil && spec.Profile != "" {
		return nil, fmt.Errorf("mapping %q profile: %w", spec.Name, profErr)
	}
	return mapping.ExportStructureMap(spec, prof), nil
}

// CheckGuideUpgrade detects profile changes when upgrading a DHA guide and flags affected mappings.
func (a *FHIRAdapter) CheckGuideUpgrade(newProfile *profiles.ProfileDefinition) []UpgradeImpact {
	if newProfile == nil || a.ready() != nil {
		return nil
	}
	oldProf, _, err := a.profiles.ResolveProfile(newProfile.Guide, "", newProfile.ID)
	if err != nil {
		return nil
	}
	changes := profiles.DiffProfiles(oldProf, newProfile)
	if len(changes) == 0 {
		return nil
	}

	var impacts []UpgradeImpact
	for _, spec := range a.mapper.ListSpecs() {
		if a.effectiveSpecGuide(spec) == newProfile.Guide && (spec.Profile == newProfile.ID || strings.EqualFold(spec.Resource, newProfile.ResourceType)) {
			impacts = append(impacts, UpgradeImpact{
				MappingName: spec.Name,
				ProfileID:   newProfile.ID,
				Changes:     changes,
			})
		}
	}
	return impacts
}

// FetchAndTransform executes Mode B managed ingestion from the configured SourceConnector.
func (a *FHIRAdapter) FetchAndTransform(ctx context.Context, mappingName, collection string, opts sources.QueryOptions) ([]*TransformResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := a.ready(); err != nil {
		return nil, err
	}
	if sources.IsNilConnector(a.cfg.SourceConnector) {
		return nil, fmt.Errorf("a SourceConnector is required for managed transformation")
	}
	if strings.TrimSpace(collection) == "" {
		return nil, fmt.Errorf("a collection or table name is required for managed transformation")
	}
	if opts.Limit < 0 || opts.Offset < 0 {
		return nil, fmt.Errorf("query limit and offset must be nonnegative")
	}
	if err := a.cfg.SourceConnector.Connect(ctx); err != nil {
		return nil, err
	}
	rows, err := a.cfg.SourceConnector.FetchRecords(ctx, collection, opts)
	if err != nil {
		return nil, err
	}
	results := make([]*TransformResult, 0, len(rows))
	for _, row := range rows {
		tr, err := a.ToFHIRContext(ctx, mappingName, row)
		if err != nil {
			return nil, err
		}
		results = append(results, tr)
	}
	return results, nil
}

// ExchangeBundle submits a validated FHIR Bundle to HIE/SHA via the configured ExchangeClient.
func (a *FHIRAdapter) ExchangeBundle(ctx context.Context, bundle map[string]any) (*exchange.ExchangeResponse, error) {
	return a.ExchangeBundleWithOptions(ctx, bundle, exchange.SubmissionOptions{})
}

// ExchangeBundleWithOptions validates the Bundle and submits it with the
// supplied idempotency key and retry settings.
func (a *FHIRAdapter) ExchangeBundleWithOptions(ctx context.Context, bundle map[string]any, opts exchange.SubmissionOptions) (*exchange.ExchangeResponse, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	if a.cfg.ExchangeClient == nil {
		return nil, fmt.Errorf("an ExchangeClient is required for bundle submission")
	}
	if bundle["resourceType"] != "Bundle" {
		return nil, fmt.Errorf("expected a Bundle")
	}
	if a.cfg.ExchangeClient.Stage() == exchange.StageProduction && a.cfg.PackageCache == "" {
		return nil, fmt.Errorf("production exchange requires the pinned FHIR package cache")
	}
	valRes := a.validator.ValidateContext(ctx, a.cfg.Guide, a.cfg.Version, "", bundle)
	if !valRes.Valid {
		return nil, fmt.Errorf("refusing to exchange invalid Bundle (%d errors)", valRes.ErrorCount())
	}
	return a.cfg.ExchangeClient.SubmitBundleWithOptions(ctx, bundle, opts)
}

func rewriteReferences(node any, mappingTable map[string]string) {
	rewriteReferencesDepth(node, mappingTable, 0)
}

func rewriteReferencesDepth(node any, mappingTable map[string]string, depth int) {
	if depth > limits.MaxJSONDepth {
		return
	}
	switch v := node.(type) {
	case map[string]any:
		if ref, ok := v["reference"].(string); ok {
			if replacement, found := mappingTable[ref]; found {
				v["reference"] = replacement
			}
		}
		for _, child := range v {
			rewriteReferencesDepth(child, mappingTable, depth+1)
		}
	case []any:
		for _, item := range v {
			rewriteReferencesDepth(item, mappingTable, depth+1)
		}
	}
}
