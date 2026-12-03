package tests

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	kenyafhir "github.com/villefridus-ii-gitau/kenya-fhir"
	"github.com/villefridus-ii-gitau/kenya-fhir/api"
	"github.com/villefridus-ii-gitau/kenya-fhir/engine"
	"github.com/villefridus-ii-gitau/kenya-fhir/exchange"
	"github.com/villefridus-ii-gitau/kenya-fhir/mapping"
	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
	"github.com/villefridus-ii-gitau/kenya-fhir/routes"
	"github.com/villefridus-ii-gitau/kenya-fhir/sources"
	"github.com/villefridus-ii-gitau/kenya-fhir/sources/generic"
	"github.com/villefridus-ii-gitau/kenya-fhir/sources/nosql"
	sqlsource "github.com/villefridus-ii-gitau/kenya-fhir/sources/sql"
	"github.com/villefridus-ii-gitau/kenya-fhir/terminology"
	"github.com/villefridus-ii-gitau/kenya-fhir/validation"
	"github.com/villefridus-ii-gitau/kenya-fhir/verify"
)

const misuseMapping = `
name: patient_mapping
guide: core
resource: Patient
profile: kenya-core-patient
fields:
  patient_id:
    target: id
`

const typoGuideMapping = `
name: typo_guide
guide: coree
resource: Patient
fields:
  patient_id:
    target: id
`

func noPanic(t *testing.T, name string, fn func()) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("panic in %s: %v", name, r)
		}
	}()
	fn()
}

func requireHint(t *testing.T, err error, name string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: expected an error", name)
	}
	if !strings.Contains(err.Error(), "did you mean") {
		t.Fatalf("%s: expected a typo suggestion, got: %v", name, err)
	}
}

func newMisuseAdapter(t *testing.T) *engine.FHIRAdapter {
	t.Helper()
	a, err := engine.NewAdapter(engine.Config{Guide: profiles.GuideCore})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// Mistyped guide, profile-pack and mapping identifiers must produce an
// actionable "did you mean" error instead of silently falling back or
// returning an opaque failure.
func TestMisspelledIdentifiersGetSuggestions(t *testing.T) {
	reg := profiles.NewRegistry()
	_, err := reg.ResolveGuide("coree")
	requireHint(t, err, "ResolveGuide(coree)")
	if !strings.Contains(err.Error(), `"core"`) {
		t.Fatalf("suggested wrong guide: %v", err)
	}

	_, err = routes.PredefinedPack("eclaimz")
	requireHint(t, err, "PredefinedPack(eclaimz)")
	if !strings.Contains(err.Error(), `"eclaims"`) {
		t.Fatalf("suggested wrong pack: %v", err)
	}

	_, err = engine.NewAdapter(engine.Config{Guide: profiles.GuideID("nccpp")})
	requireHint(t, err, "NewAdapter(misspelled guide)")

	a := newMisuseAdapter(t)
	if _, err = a.RegisterMapping([]byte(misuseMapping)); err != nil {
		t.Fatal(err)
	}
	_, err = a.ToFHIR("patient_mappng", map[string]any{"patient_id": "P1"})
	requireHint(t, err, "ToFHIR(misspelled mapping)")
	if !strings.Contains(err.Error(), "patient_mapping") {
		t.Fatalf("suggested wrong mapping: %v", err)
	}

	_, err = a.ExportStructureMap("patient_mappng")
	requireHint(t, err, "ExportStructureMap(misspelled mapping)")

	// A guide typo inside an inline mapping must not silently degrade to base
	// FHIR R4 validation.
	_, err = kenyafhir.Transform([]byte(typoGuideMapping), map[string]any{"patient_id": "P1"})
	requireHint(t, err, "Transform(misspelled guide in mapping)")

	// A known guide with no profile may still legitimately fall back to base R4.
	res, err := kenyafhir.Transform([]byte(`
name: base_patient
guide: core
resource: Patient
fields:
  patient_id:
    target: id
`), map[string]any{"patient_id": "P1"})
	if err != nil || res.Resource["resourceType"] != "Patient" {
		t.Fatalf("base resource fallback broke: err=%v res=%+v", err, res)
	}
}

func TestMisspelledProfileTransformAndConceptMap(t *testing.T) {
	reg := profiles.NewRegistry()
	_, _, err := reg.ResolveProfile(profiles.GuideCore, "", "kenya-core-paitent")
	requireHint(t, err, "ResolveProfile(misspelled profile)")

	_, err = kenyafhir.ParseMapping([]byte(`
name: bad_transform
guide: core
resource: Patient
fields:
  patient_id:
    target: id
    transform: lowerr
`))
	requireHint(t, err, "ParseMapping(misspelled transform)")
	if !strings.Contains(err.Error(), "lower") {
		t.Fatalf("suggested wrong transform: %v", err)
	}

	terms := terminology.NewRegistry()
	_, err = terms.Translate("kenya-gende", "F")
	requireHint(t, err, "Translate(misspelled concept map)")

	_, err = terms.Translate("kenya-gender", "femal")
	requireHint(t, err, "Translate(misspelled code)")

	// A mapping that references an unknown ConceptMap fails loudly at use time.
	a := newMisuseAdapter(t)
	spec, err := a.RegisterMapping([]byte(`
name: bad_cmap
guide: core
resource: Patient
fields:
  gender:
    target: gender
    concept_map: kenya-gende
`))
	if err != nil {
		t.Fatal(err)
	}
	_, err = a.TransformSpec(spec, map[string]any{"gender": "F"})
	requireHint(t, err, "TransformSpec(misspelled concept map)")
}

func TestMisspelledExchangeStageGetsSuggestion(t *testing.T) {
	client := exchange.NewClient(exchange.Config{
		BaseURL: "https://hie.example.go.ke/fhir",
		Stage:   exchange.EnvironmentStage("sandboxn"),
	})
	_, err := client.SubmitBundle(context.Background(), map[string]any{"resourceType": "Bundle"})
	requireHint(t, err, "SubmitBundle(misspelled stage)")
	if !strings.Contains(err.Error(), "sandbox") {
		t.Fatalf("suggested wrong stage: %v", err)
	}
}

func TestHTTPMisspelledGuideAndPrefix(t *testing.T) {
	a := newMisuseAdapter(t)
	srv := api.NewServer(a)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/profiles?guide=coree", nil))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "did you mean") {
		t.Fatalf("expected 400 with suggestion, got %d %s", rec.Code, rec.Body.String())
	}

	// A malformed mount prefix used to make http.ServeMux panic.
	noPanic(t, "Mount(invalid prefix)", func() {
		_, mountErr := api.Mount(http.NewServeMux(), a, api.MountOptions{Prefix: "{bad"})
		if mountErr == nil {
			t.Error("expected invalid mount prefix error")
		}
	})
}

func TestInvalidBundleConfigurationRejected(t *testing.T) {
	a := newMisuseAdapter(t)
	ctx := context.Background()

	cases := []struct {
		name string
		opts engine.BundleOptions
		item []engine.BundleItem
	}{
		{"misspelled type", engine.BundleOptions{Type: "transactin"}, nil},
		{"unknown type", engine.BundleOptions{Type: "banana"}, nil},
		{"bad timestamp", engine.BundleOptions{Timestamp: "yesterday"}, nil},
		{"bad fullUrl base", engine.BundleOptions{FullURLBase: "ftp://example.com"}, nil},
		{"misspelled method", engine.BundleOptions{}, []engine.BundleItem{{Resource: map[string]any{"resourceType": "Patient"}, Method: "DELEET"}}},
		{"ambiguous item", engine.BundleOptions{}, []engine.BundleItem{{
			Resource: map[string]any{"resourceType": "Patient"},
			Mapping:  []byte(misuseMapping),
		}}},
	}
	for _, tc := range cases {
		if _, _, err := a.ComposeBundleContext(ctx, tc.opts, tc.item); err == nil {
			t.Errorf("%s: expected an error", tc.name)
		}
	}
	if _, _, err := a.ComposeBundleContext(ctx, engine.BundleOptions{Type: "transactin"}, nil); err == nil || !strings.Contains(err.Error(), "did you mean") {
		t.Fatalf("expected type suggestion, got %v", err)
	}
}

func TestInvalidExchangeConfigRejected(t *testing.T) {
	cases := []exchange.Config{
		{BaseURL: "https://example.go.ke", MaxRetries: -1},
		{BaseURL: "https://example.go.ke", InitialBackoff: -1},
		{BaseURL: "https://example.go.ke", Timeout: -1},
		{BaseURL: "https://example.go.ke", RequestsPerSecond: -1},
		{BaseURL: "https://example.go.ke", AuditCapacity: -1},
	}
	for i, cfg := range cases {
		client := exchange.NewClient(cfg)
		if _, err := client.SubmitBundle(context.Background(), map[string]any{"resourceType": "Bundle"}); err == nil {
			t.Errorf("case %d: expected config error", i)
		}
	}
}

func TestTypedNilConnectorIsHarmless(t *testing.T) {
	var typedNil *generic.Connector
	cfg := kenyafhir.WithSource(engine.Config{}, typedNil)
	if !sources.IsNilConnector(cfg.SourceConnector) {
		t.Fatal("typed nil connector was not detected")
	}
	a, err := engine.NewAdapter(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if a.SourceConnector() != nil {
		t.Fatal("typed nil connector was not normalized to nil")
	}
	_, err = a.FetchAndTransform(context.Background(), "patient_mapping", "patients", sources.QueryOptions{})
	if err == nil || !strings.Contains(err.Error(), "SourceConnector") {
		t.Fatalf("expected missing connector error, got %v", err)
	}
}

func TestNoPanicOnMalformedPublicInputs(t *testing.T) {
	noPanic(t, "Transform(nil)", func() { _, _ = kenyafhir.Transform(nil, nil) })
	noPanic(t, "TransformJSON(nil)", func() { _, _ = kenyafhir.TransformJSON(nil, nil) })
	noPanic(t, "FromFHIR(nil)", func() { _, _ = kenyafhir.FromFHIR(nil, nil) })
	noPanic(t, "Validate(nil)", func() { _, _ = kenyafhir.Validate(nil) })
	noPanic(t, "ValidateJSON(nil)", func() { _, _ = kenyafhir.ValidateJSON(nil) })
	noPanic(t, "ParseMapping(nil)", func() { _, _ = kenyafhir.ParseMapping(nil) })
	noPanic(t, "LoadMappingsDir(missing)", func() { _, _ = kenyafhir.LoadMappingsDir("does-not-exist") })
	noPanic(t, "ParseRoutePack(nil)", func() { _, _ = routes.ParseRoutePack(nil) })
	noPanic(t, "PredefinedRoutePack(bogus)", func() { _, _ = kenyafhir.PredefinedRoutePack("bogus") })

	e := mapping.NewEngine(nil, nil)
	noPanic(t, "RegisterSpec(nil)", func() { e.RegisterSpec(nil) })
	noPanic(t, "Transform(nil spec)", func() { _, _ = e.Transform(nil, nil) })
	noPanic(t, "ReverseTransform(nil spec)", func() { _, _ = e.ReverseTransform(nil, nil) })
	noPanic(t, "ExportStructureMap(nil spec)", func() { _ = mapping.ExportStructureMap(nil, nil) })
	noPanic(t, "ImportStructureMap(nil)", func() { _, _ = mapping.ImportStructureMap(nil) })

	reg := profiles.NewRegistry()
	noPanic(t, "RegisterGuide(nil)", func() { reg.RegisterGuide(nil) })
	noPanic(t, "RegisterProfile(nil)", func() { reg.RegisterProfile(nil) })
	noPanic(t, "ResolveGuide(empty)", func() { _, _ = reg.ResolveGuide("") })
	noPanic(t, "ResolveProfile(empty)", func() { _, _, _ = reg.ResolveProfile("", "", "") })

	terms := terminology.NewRegistry()
	noPanic(t, "Translate(empty)", func() { _, _ = terms.Translate("", "") })
	noPanic(t, "RegisterConceptMap(nil)", func() { terms.RegisterConceptMap("empty", "", "", nil) })

	v := validation.NewValidatorWithPackageCache(nil, "")
	noPanic(t, "ValidateResource(nil)", func() { _ = v.ValidateResource("core", "", "", nil) })
	noPanic(t, "ToOperationOutcome(zero)", func() { _ = validation.ToOperationOutcome(validation.ValidationResult{}) })

	a := newMisuseAdapter(t)
	noPanic(t, "TransformSpec(nil)", func() { _, _ = a.TransformSpec(nil, nil) })
	noPanic(t, "FromFHIRSpec(nil)", func() { _, _ = a.FromFHIRSpec(nil, nil) })
	noPanic(t, "CheckGuideUpgrade(nil)", func() { _ = a.CheckGuideUpgrade(nil) })
	noPanic(t, "ExchangeBundle(nil)", func() { _, _ = a.ExchangeBundle(context.Background(), nil) })
	noPanic(t, "ComposeBundle(nil items)", func() { _, _, _ = a.ComposeBundle(engine.BundleOptions{}, nil) })
}

func TestZeroValueObjectsDoNotPanic(t *testing.T) {
	noPanic(t, "zero adapter.TransformSpec", func() {
		_, _ = (&engine.FHIRAdapter{}).TransformSpec(nil, nil)
	})
	noPanic(t, "zero adapter.Validate", func() {
		_ = (&engine.FHIRAdapter{}).Validate(map[string]any{"resourceType": "Patient"}, "")
	})
	noPanic(t, "nil adapter accessors", func() {
		var a *engine.FHIRAdapter
		_ = a.Profiles()
		_ = a.Mapper()
		_ = a.Validator()
		_ = a.Terminology()
		_ = a.SourceConnector()
		_, _ = a.ToFHIR("x", nil)
	})
	noPanic(t, "zero mapping engine.RegisterSpec", func() {
		(&mapping.Engine{}).RegisterSpec(&mapping.MappingSpec{Name: "x", Resource: "Patient"})
	})
	noPanic(t, "zero profile registry.RegisterGuide", func() {
		(&profiles.Registry{}).RegisterGuide(&profiles.GuideDescriptor{ID: "test"})
	})
	noPanic(t, "zero terminology registry.RegisterConceptMap", func() {
		(&terminology.Registry{}).RegisterConceptMap("x", "a", "b", map[string]terminology.Coding{
			"K": {System: "s", Code: "k"},
		})
	})
	noPanic(t, "zero validator.ValidateResource", func() {
		_ = (&validation.Validator{}).ValidateResource("core", "", "", map[string]any{"resourceType": "Patient"})
	})

	rec := httptest.NewRecorder()
	noPanic(t, "zero api.Server.ServeHTTP", func() {
		(&api.Server{}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	})
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("zero server returned %d, want 503", rec.Code)
	}
}

type fakeQueryExecutor struct{}

func (*fakeQueryExecutor) PingContext(context.Context) error { return nil }
func (*fakeQueryExecutor) QueryRows(context.Context, string, ...any) ([]map[string]any, error) {
	return nil, nil
}
func (*fakeQueryExecutor) Close() error { return nil }

func TestSourceConnectorMisuseDoesNotPanic(t *testing.T) {
	ctx := context.Background()

	noPanic(t, "nosql connector without store", func() {
		c := nosql.NewConnector("mongodb", nil)
		if err := c.Connect(ctx); err == nil {
			t.Error("expected missing store error")
		}
		_, _ = c.DiscoverSchema(ctx)
		_, _ = c.FetchRecords(ctx, "patients", sources.QueryOptions{})
		_, _ = c.TrackChanges(ctx, "patients", "")
		_ = c.Close()
	})
	noPanic(t, "nosql connector with typed nil store", func() {
		var store *nosql.MemoryDocumentStore
		c := nosql.NewConnector("mongodb", store)
		_, _ = c.DiscoverSchema(ctx)
		_, _ = c.FetchRecords(ctx, "patients", sources.QueryOptions{})
	})
	noPanic(t, "zero nosql connector", func() {
		c := &nosql.Connector{}
		_, _ = c.DiscoverSchema(ctx)
		_, _ = c.FetchRecords(ctx, "patients", sources.QueryOptions{})
	})
	noPanic(t, "zero memory document store", func() {
		(&nosql.MemoryDocumentStore{}).Insert("patients", map[string]any{"id": "P1"})
	})

	noPanic(t, "zero generic connector", func() {
		c := &generic.Connector{}
		c.AddRecords("patients", map[string]any{"id": "P1"})
		_ = c.LoadJSON("more", []byte(`[{"id":"P2"}]`))
		_, _ = c.FetchRecords(ctx, "patients", sources.QueryOptions{})
	})

	noPanic(t, "sql connector without executor", func() {
		c := sqlsource.NewConnector(sqlsource.DialectSQLite, "", nil)
		if err := c.Connect(ctx); err == nil {
			t.Error("expected missing executor error")
		}
		_, _ = c.DiscoverSchema(ctx)
		_, _ = c.FetchRecords(ctx, "patients", sources.QueryOptions{})
		_, _ = c.TrackChanges(ctx, "patients", "")
		_ = c.Close()
	})
	noPanic(t, "sql connector with typed nil executor", func() {
		var exec *fakeQueryExecutor
		c := sqlsource.NewConnector(sqlsource.DialectSQLite, "", exec)
		_, _ = c.DiscoverSchema(ctx)
		_, _ = c.FetchRecords(ctx, "patients", sources.QueryOptions{})
	})
}

func TestVerifyUnknownRouteGetsSuggestion(t *testing.T) {
	runner := verify.NewRunner(verify.Options{
		Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),
	})
	report, err := runner.RunSuite(context.Background(), &verify.VerifySuite{
		Cases: []verify.TestCase{{RouteID: "core.patient.to_fhirr"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Cases) != 1 || !strings.Contains(report.Cases[0].Error, "did you mean") {
		t.Fatalf("expected route suggestion, got %+v", report.Cases)
	}
}
