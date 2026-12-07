// Package kenyafhir provides the public Go SDK facade for the Kenya DHA FHIR R4 Integration Engine.
//
// Mode A (data transformation only) requires no database driver or credentials:
// callers pass plain Go maps/structs, transform them with ToFHIR/FromFHIR, compose
// Bundles, and validate conformance against all six Kenya DHA Implementation Guides.
//
// Mode B (managed integration) optionally attaches a sources.Connector (SQL, NoSQL,
// or generic CSV/JSON) and an exchange.Client for stage-gated HIE/SHA submission.
//
// Callers exposing HTTP APIs can import predefined domain routes with MountRoutes
// instead of typing route strings manually, and validate their database records
// against those routes with NewVerifier.
package kenyafhir

import (
	"net/http"

	"github.com/villefridus-ii-gitau/kenya-fhir/api"
	"github.com/villefridus-ii-gitau/kenya-fhir/engine"
	"github.com/villefridus-ii-gitau/kenya-fhir/exchange"
	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
	"github.com/villefridus-ii-gitau/kenya-fhir/routes"
	"github.com/villefridus-ii-gitau/kenya-fhir/sources"
	"github.com/villefridus-ii-gitau/kenya-fhir/verify"
)

// Adapter is the main SDK entry point wrapping engine.FHIRAdapter.
type Adapter = engine.FHIRAdapter

// Config configures an Adapter for Mode A transformation or Mode B managed integration.
type Config = engine.Config

// TransformResult holds the generated FHIR resource, indented JSON, and validation report.
type TransformResult = engine.TransformResult

// BundleOptions controls Bundle type, UUID fullUrl generation, and reference rewriting.
type BundleOptions = engine.BundleOptions

// BundleItem represents either a pre-built FHIR resource or a mapping+record pair to bundle.
type BundleItem = engine.BundleItem

// GuideID identifies one of the six Kenya Digital Health Agency Implementation Guides.
type GuideID = profiles.GuideID

// MountOptions configures mounting predefined Kenya FHIR HTTP routes onto an *http.ServeMux.
type MountOptions = api.MountOptions

// RouteSpec describes a single predefined or imported HTTP route.
type RouteSpec = routes.RouteSpec

// RoutePack groups RouteSpecs under an optional URL prefix.
type RoutePack = routes.RoutePack

// VerifySuite defines database-backed API tests and expected output assertions.
type VerifySuite = verify.VerifySuite

// VerificationReport summarizes the outcome of running a VerifySuite.
type VerificationReport = verify.VerificationReport

// Official Kenya DHA Implementation Guide identifiers.
const (
	GuideCore    = profiles.GuideCore
	GuideEClaims = profiles.GuideEClaims
	GuideKPS     = profiles.GuideKPS
	GuideERx     = profiles.GuideERx
	GuideEMS     = profiles.GuideEMS
	GuideNCCP    = profiles.GuideNCCP
)

// NewAdapter initializes a Kenya FHIR Adapter for Mode A (pure data transformation)
// or Mode B (managed source connector and HIE/SHA exchange).
func NewAdapter(cfg Config) (*Adapter, error) {
	return engine.NewAdapter(cfg)
}

// NewExchangeClient creates an HIE/SHA FHIR exchange client with stage gating and audit logging.
func NewExchangeClient(cfg exchange.Config) *exchange.Client {
	return exchange.NewClient(cfg)
}

// ValidateExchangeConfig reports exchange configuration mistakes (including
// the production certification gate) without submitting anything.
func ValidateExchangeConfig(cfg exchange.Config) error {
	return exchange.ValidateConfig(cfg)
}

// WithSource attaches a Mode B source connector to a Config. A typed-nil
// connector is normalized to nil so it cannot panic on first use.
func WithSource(cfg Config, conn sources.Connector) Config {
	if sources.IsNilConnector(conn) {
		cfg.SourceConnector = nil
		return cfg
	}
	cfg.SourceConnector = conn
	return cfg
}

// MountRoutes creates an HTTP server with predefined Kenya DHA routes imported
// and mounts it onto mux under opts.Prefix.
func MountRoutes(mux *http.ServeMux, adapter *Adapter, opts MountOptions) (*api.Server, error) {
	return api.Mount(mux, adapter, opts)
}

// PredefinedRoutePack returns a ready-to-import RoutePack for a guide ("core",
// "eclaims", "kps", "erx", "ems", "nccp") or "all".
func PredefinedRoutePack(name string) (*RoutePack, error) {
	return routes.PredefinedPack(name)
}

// LoadRoutePackFile parses a custom YAML or JSON RoutePack file from disk.
func LoadRoutePackFile(path string) (*RoutePack, error) {
	return routes.LoadRoutePackFile(path)
}

// NewVerifier creates a database-backed API verification runner.
func NewVerifier(opts verify.Options) *verify.Runner {
	return verify.NewRunner(opts)
}
