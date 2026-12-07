// Package kenyafhir is the importable Go API for the Kenya DHA FHIR R4
// Integration SDK.
//
// Import it as:
//
//	import "github.com/villefridus-ii-gitau/kenya-fhir"
//
// For one-off work you do not need to construct an adapter: pass a mapping to
// Transform, TransformJSON, FromFHIR or Validate and call the function directly.
// Long-running services should create one adapter with NewAdapter and reuse it.
//
// All validation happens locally: no patient data is sent over the network.
package kenyafhir

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"os"
	"sync"

	"github.com/villefridus-ii-gitau/kenya-fhir/api"
	"github.com/villefridus-ii-gitau/kenya-fhir/engine"
	"github.com/villefridus-ii-gitau/kenya-fhir/exchange"
	"github.com/villefridus-ii-gitau/kenya-fhir/internal/jsonutil"
	"github.com/villefridus-ii-gitau/kenya-fhir/internal/limits"
	mappingpkg "github.com/villefridus-ii-gitau/kenya-fhir/mapping"
	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
	"github.com/villefridus-ii-gitau/kenya-fhir/routes"
	sdk "github.com/villefridus-ii-gitau/kenya-fhir/sdk/go"
	"github.com/villefridus-ii-gitau/kenya-fhir/sources"
	"github.com/villefridus-ii-gitau/kenya-fhir/validation"
	"github.com/villefridus-ii-gitau/kenya-fhir/verify"
)

// Core SDK types are re-exported so callers only need this one import.
type (
	// Adapter is the stateful engine used by NewAdapter.
	Adapter = engine.FHIRAdapter
	// Config configures NewAdapter.
	Config = engine.Config
	// TransformResult holds a generated resource, its JSON and validation report.
	TransformResult = engine.TransformResult
	// BundleOptions controls Bundle composition.
	BundleOptions = engine.BundleOptions
	// BundleItem is one entry of a Bundle.
	BundleItem = engine.BundleItem
	// UpgradeImpact describes a mapping affected by a guide upgrade.
	UpgradeImpact = engine.UpgradeImpact
	// MappingSpec is a parsed declarative mapping.
	MappingSpec = mappingpkg.MappingSpec
	// GuideID identifies a Kenya DHA implementation guide.
	GuideID = profiles.GuideID
	// ValidationResult is the outcome of conformance validation.
	ValidationResult = validation.ValidationResult
	// Issue is one validation finding.
	Issue = validation.Issue
	// Severity is an issue severity.
	Severity = validation.Severity
	// MountOptions configures HTTP route mounting.
	MountOptions = api.MountOptions
	// RouteSpec describes an HTTP route.
	RouteSpec = routes.RouteSpec
	// RoutePack groups routes under an optional prefix.
	RoutePack = routes.RoutePack
	// ExchangeConfig configures an HIE/SHA exchange client.
	ExchangeConfig = exchange.Config
	// ExchangeResponse is the result of an exchange submission.
	ExchangeResponse = exchange.ExchangeResponse
	// SubmissionOptions controls idempotency and retries for a submission.
	SubmissionOptions = exchange.SubmissionOptions
	// ExchangeClient submits FHIR bundles to HIE/SHA endpoints.
	ExchangeClient = exchange.Client
	// Connector is the Mode B source interface.
	Connector = sources.Connector
	// QueryOptions controls paginated source reads.
	QueryOptions = sources.QueryOptions
	// VerifySuite defines database-backed API tests.
	VerifySuite = verify.VerifySuite
	// VerificationReport summarizes a verification run.
	VerificationReport = verify.VerificationReport
	// VerifyOptions configures NewVerifier.
	VerifyOptions = verify.Options
)

// Official Kenya DHA implementation guide identifiers.
const (
	GuideCore    = profiles.GuideCore
	GuideEClaims = profiles.GuideEClaims
	GuideKPS     = profiles.GuideKPS
	GuideERx     = profiles.GuideERx
	GuideEMS     = profiles.GuideEMS
	GuideNCCP    = profiles.GuideNCCP
)

// Exchange stages and validation severities.
const (
	StageSandbox       = exchange.StageSandbox
	StageIntegration   = exchange.StageIntegration
	StageCertification = exchange.StageCertification
	StageProduction    = exchange.StageProduction

	SeverityError   = validation.SeverityError
	SeverityWarning = validation.SeverityWarning
	SeverityInfo    = validation.SeverityInfo
)

// ErrCertificationRequired blocks production exchange without an attestation.
var ErrCertificationRequired = exchange.ErrCertificationRequired

// Option customises the stateless helper functions in this package. When no
// option is supplied the Kenya Core guide at its pinned version is used.
type Option func(*options)

type options struct {
	guide        profiles.GuideID
	version      string
	strict       bool
	packageCache string
}

func defaultOptions() options {
	return options{
		guide:        profiles.GuideCore,
		packageCache: os.Getenv("KENYA_FHIR_PACKAGE_CACHE"),
	}
}

// WithGuide selects an implementation guide (GuideCore, GuideEClaims, ...).
func WithGuide(guide GuideID) Option { return func(o *options) { o.guide = guide } }

// WithVersion pins a guide version. An empty value uses the installed version.
func WithVersion(version string) Option { return func(o *options) { o.version = version } }

// WithStrictValidation makes transformation and reverse mapping fail on
// conformance errors instead of returning a report alongside the result.
func WithStrictValidation(strict bool) Option { return func(o *options) { o.strict = strict } }

// WithPackageCache selects a directory of verified pinned HL7 dependencies.
// Validation otherwise uses the embedded FHIR R4 definitions.
func WithPackageCache(dir string) Option { return func(o *options) { o.packageCache = dir } }

func resolveOptions(opts []Option) options {
	o := defaultOptions()
	for _, apply := range opts {
		if apply != nil {
			apply(&o)
		}
	}
	if o.guide == "" {
		o.guide = profiles.GuideCore
	}
	return o
}

// adapterEntry ensures a cached adapter is built exactly once even when many
// goroutines ask for the same configuration at the same time.
type adapterEntry struct {
	once    sync.Once
	adapter *engine.FHIRAdapter
	err     error
}

const maxCachedAdapters = 128

var (
	cacheMu      sync.Mutex
	adapterCache = make(map[options]*adapterEntry)
	cacheOrder   []options
)

func adapterFor(o options) (*engine.FHIRAdapter, error) {
	cacheMu.Lock()
	entry, ok := adapterCache[o]
	if !ok {
		entry = &adapterEntry{}
		adapterCache[o] = entry
		cacheOrder = append(cacheOrder, o)
		if len(cacheOrder) > maxCachedAdapters {
			oldest := cacheOrder[0]
			cacheOrder[0] = options{}
			cacheOrder = cacheOrder[1:]
			delete(adapterCache, oldest)
		}
	}
	cacheMu.Unlock()

	entry.once.Do(func() { entry.adapter, entry.err = newAdapterFor(o) })
	return entry.adapter, entry.err
}

// Parsed mappings are immutable during transformation, so they can be shared
// by concurrent callers. Bounded like the adapter cache to avoid unbounded
// growth when callers supply many distinct inline mappings.
const maxCachedMappings = 128

var (
	mappingMu      sync.Mutex
	parsedMappings = make(map[[32]byte]*MappingSpec)
	mappingOrder   [][32]byte
)

func parsedMapping(raw []byte) (*MappingSpec, error) {
	key := sha256.Sum256(raw)
	mappingMu.Lock()
	if spec, ok := parsedMappings[key]; ok {
		mappingMu.Unlock()
		return spec, nil
	}
	mappingMu.Unlock()

	spec, err := mappingpkg.ParseMapping(raw)
	if err != nil {
		return nil, err
	}
	mappingMu.Lock()
	defer mappingMu.Unlock()
	if existing, ok := parsedMappings[key]; ok {
		return existing, nil
	}
	parsedMappings[key] = spec
	mappingOrder = append(mappingOrder, key)
	if len(mappingOrder) > maxCachedMappings {
		oldest := mappingOrder[0]
		mappingOrder = mappingOrder[1:]
		delete(parsedMappings, oldest)
	}
	return spec, nil
}

func newAdapterFor(o options) (*engine.FHIRAdapter, error) {
	return engine.NewAdapter(engine.Config{
		Guide:            o.guide,
		Version:          o.version,
		StrictValidation: o.strict,
		PackageCache:     o.packageCache,
	})
}

// Transform maps an application record to a validated FHIR R4 resource using
// an inline YAML or JSON mapping. It is the fastest way to use the SDK from Go.
func Transform(mapping []byte, record map[string]any, opts ...Option) (*TransformResult, error) {
	spec, err := parsedMapping(mapping)
	if err != nil {
		return nil, err
	}
	adapter, err := adapterFor(resolveOptions(opts))
	if err != nil {
		return nil, err
	}
	return adapter.TransformSpec(spec, record)
}

// TransformJSON is Transform for a JSON-encoded application record. It preserves
// numeric literals as json.Number in dynamically typed fields.
func TransformJSON(mapping, recordJSON []byte, opts ...Option) (*TransformResult, error) {
	var record map[string]any
	if err := jsonutil.Unmarshal(recordJSON, &record); err != nil {
		return nil, fmt.Errorf("parsing application record: %w", err)
	}
	return Transform(mapping, record, opts...)
}

// TransformFile reads a mapping from disk and transforms record with it.
func TransformFile(mappingPath string, record map[string]any, opts ...Option) (*TransformResult, error) {
	raw, err := limits.ReadFileBounded(mappingPath, limits.MaxConfigFileBytes)
	if err != nil {
		return nil, fmt.Errorf("reading mapping %q: %w", mappingPath, err)
	}
	return Transform(raw, record, opts...)
}

// FromFHIR reverse-maps a FHIR R4 resource (map, []byte or JSON string) back to
// application fields using an inline YAML or JSON mapping.
func FromFHIR(mapping []byte, resource any, opts ...Option) (map[string]any, error) {
	spec, err := parsedMapping(mapping)
	if err != nil {
		return nil, err
	}
	adapter, err := adapterFor(resolveOptions(opts))
	if err != nil {
		return nil, err
	}
	return adapter.FromFHIRSpec(spec, resource)
}

// Validate checks a resource against the selected guide. It never downloads
// definitions and never transmits the resource.
func Validate(resource map[string]any, opts ...Option) (ValidationResult, error) {
	o := resolveOptions(opts)
	adapter, err := adapterFor(o)
	if err != nil {
		return ValidationResult{}, err
	}
	return adapter.Validate(resource, ""), nil
}

// ValidateJSON is Validate for a JSON-encoded FHIR resource.
func ValidateJSON(resourceJSON []byte, opts ...Option) (ValidationResult, error) {
	var resource map[string]any
	if err := jsonutil.Unmarshal(resourceJSON, &resource); err != nil {
		return ValidationResult{}, fmt.Errorf("parsing FHIR resource: %w", err)
	}
	return Validate(resource, opts...)
}

// ComposeBundle builds and validates a FHIR Bundle from resources or mapping
// and record pairs.
func ComposeBundle(bundleOpts BundleOptions, items []BundleItem, opts ...Option) (map[string]any, ValidationResult, error) {
	o := resolveOptions(opts)
	adapter, err := adapterFor(o)
	if err != nil {
		return nil, ValidationResult{}, err
	}
	return adapter.ComposeBundle(bundleOpts, items)
}

// ParseMapping parses a YAML or JSON declarative mapping.
func ParseMapping(data []byte) (*MappingSpec, error) { return mappingpkg.ParseMapping(data) }

// LoadMappingsDir parses every mapping file in dir.
func LoadMappingsDir(dir string) ([]*MappingSpec, error) { return mappingpkg.LoadMappingsDir(dir) }

// ToOperationOutcome converts a validation report into a FHIR OperationOutcome.
func ToOperationOutcome(result ValidationResult) map[string]any {
	return validation.ToOperationOutcome(result)
}

// NewAdapter creates a reusable, stateful adapter for services. Prefer the
// one-shot Transform/Validate helpers for scripts and tests.
func NewAdapter(cfg Config) (*Adapter, error) { return sdk.NewAdapter(cfg) }

// WithSource attaches a Mode B source connector to an adapter Config.
func WithSource(cfg Config, conn Connector) Config { return sdk.WithSource(cfg, conn) }

// NewExchangeClient creates a stage-gated HIE/SHA exchange client.
func NewExchangeClient(cfg ExchangeConfig) *ExchangeClient { return sdk.NewExchangeClient(cfg) }

// ValidateExchangeConfig reports exchange configuration mistakes (including
// the production certification gate) without submitting anything.
func ValidateExchangeConfig(cfg ExchangeConfig) error { return sdk.ValidateExchangeConfig(cfg) }

// MountRoutes mounts the FHIR HTTP handlers (and optional guide routes) on mux.
func MountRoutes(mux *http.ServeMux, adapter *Adapter, opts MountOptions) (*api.Server, error) {
	return sdk.MountRoutes(mux, adapter, opts)
}

// PredefinedRoutePack returns the built-in route pack for a guide or "all".
func PredefinedRoutePack(name string) (*RoutePack, error) { return sdk.PredefinedRoutePack(name) }

// LoadRoutePackFile parses a YAML or JSON RoutePack from disk.
func LoadRoutePackFile(path string) (*RoutePack, error) { return sdk.LoadRoutePackFile(path) }

// NewVerifier creates a database-backed API verification runner.
func NewVerifier(opts VerifyOptions) *verify.Runner { return sdk.NewVerifier(opts) }
