package tests

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/villefridus-ii-gitau/kenya-fhir/api"
	"github.com/villefridus-ii-gitau/kenya-fhir/engine"
	"github.com/villefridus-ii-gitau/kenya-fhir/exchange"
	"github.com/villefridus-ii-gitau/kenya-fhir/mapping"
	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
	"github.com/villefridus-ii-gitau/kenya-fhir/sources"
	"github.com/villefridus-ii-gitau/kenya-fhir/sources/generic"
	"github.com/villefridus-ii-gitau/kenya-fhir/sources/nosql"
	sqlsource "github.com/villefridus-ii-gitau/kenya-fhir/sources/sql"
	"github.com/villefridus-ii-gitau/kenya-fhir/terminology"
	"github.com/villefridus-ii-gitau/kenya-fhir/validation"
	"github.com/villefridus-ii-gitau/kenya-fhir/verify"
)

func TestNilReceiversDoNotPanic(t *testing.T) {
	probe := func(label string, fn func() error) {
		noPanic(t, label, func() { _ = fn() })
	}
	ctx := context.Background()
	spec := &mapping.MappingSpec{Name: "p", Guide: profiles.GuideCore, Resource: "Patient", Fields: map[string]mapping.FieldMapping{"patient_id": {Target: "id"}}}

	var reg *profiles.Registry
	probe("profiles nil ResolveGuide", func() error { _, e := reg.ResolveGuide("core"); return e })
	probe("profiles nil ListGuides", func() error { _ = reg.ListGuides(); return nil })
	probe("profiles nil ListProfiles", func() error { _ = reg.ListProfiles(""); return nil })
	probe("profiles nil ResolveProfile", func() error { _, _, e := reg.ResolveProfile("core", "", "Patient"); return e })
	probe("profiles nil ResolveMappingProfile", func() error { _, e := reg.ResolveMappingProfile("core", "", "Patient"); return e })
	probe("profiles nil ValidationTarget", func() error { _, _, _, e := reg.ValidationTarget("core", "", ""); return e })
	probe("profiles nil HasProfileCanonical", func() error { _ = reg.HasProfileCanonical("core", "Patient", "x"); return nil })
	probe("profiles nil Archive", func() error { _ = reg.Archive("core"); return nil })
	probe("profiles nil IssuesForGuide", func() error { _ = reg.IssuesForGuide("core"); return nil })
	probe("profiles nil RegisterGuide", func() error { reg.RegisterGuide(&profiles.GuideDescriptor{ID: "x"}); return nil })
	probe("profiles nil CanonicalResourceType", func() error { _, _ = reg.CanonicalResourceType("Patient"); return nil })
	probe("profiles zero ResolveGuide", func() error { _, e := (&profiles.Registry{}).ResolveGuide("core"); return e })

	var tr *terminology.Registry
	probe("terminology nil Translate", func() error { _, e := tr.Translate("kenya-gender", "F"); return e })
	probe("terminology nil ReverseTranslate", func() error { _, _ = tr.ReverseTranslate("kenya-gender", "female"); return nil })
	probe("terminology nil ValidateCode", func() error { _, _ = tr.ValidateCodeInValueSet("u", "c"); return nil })
	probe("terminology nil RegisterConceptMap", func() error { tr.RegisterConceptMap("x", "a", "b", nil); return nil })
	probe("terminology nil Expansions", func() error { _ = tr.Expansions(); return nil })

	var me *mapping.Engine
	probe("mapping nil Transform", func() error { _, e := me.Transform(spec, map[string]any{"patient_id": "P1"}); return e })
	probe("mapping nil ReverseTransform", func() error { _, e := me.ReverseTransform(spec, map[string]any{"resourceType": "Patient"}); return e })
	probe("mapping nil ToFHIR", func() error { _, e := me.ToFHIR("p", nil); return e })
	probe("mapping nil GetSpec", func() error { _, _ = me.GetSpec("p"); return nil })
	probe("mapping nil Names", func() error { _ = me.Names(); return nil })
	probe("mapping nil RegisterSpec", func() error { me.RegisterSpec(spec); return nil })
	probe("mapping nil LoadDir", func() error { return me.LoadDir(".") })
	probe("mapping zero Transform valid spec", func() error {
		_, e := (&mapping.Engine{}).Transform(spec, map[string]any{"patient_id": "P1"})
		return e
	})
	probe("mapping zero Reverse valid spec", func() error { _, e := (&mapping.Engine{}).ReverseTransform(spec, map[string]any{}); return e })

	var v *validation.Validator
	probe("validation nil ValidateResource", func() error {
		_ = v.ValidateResource("core", "", "", map[string]any{"resourceType": "Patient"})
		return nil
	})
	probe("validation nil ValidateContext", func() error { _ = v.ValidateContext(ctx, "core", "", "", map[string]any{}); return nil })
	probe("validation nil PrepareGuide", func() error { return v.PrepareGuide(ctx, "core", "") })

	var ec *exchange.Client
	probe("exchange nil Stage", func() error { _ = ec.Stage(); return nil })
	probe("exchange nil AuditLog", func() error { _ = ec.AuditLog(); return nil })
	probe("exchange nil SubmitBundle", func() error { _, e := ec.SubmitBundle(ctx, map[string]any{"resourceType": "Bundle"}); return e })

	var gc *generic.Connector
	probe("generic nil Name", func() error { _ = gc.Name(); return nil })
	probe("generic nil Connect", func() error { return gc.Connect(ctx) })
	probe("generic nil DiscoverSchema", func() error { _, e := gc.DiscoverSchema(ctx); return e })
	probe("generic nil FetchRecords", func() error { _, e := gc.FetchRecords(ctx, "x", sources.QueryOptions{}); return e })
	probe("generic nil AddRecords", func() error { gc.AddRecords("x", nil); return nil })
	probe("generic nil LoadJSON", func() error { return gc.LoadJSON("x", []byte(`[]`)) })
	probe("generic nil LoadCSV", func() error { return gc.LoadCSV("x", strings.NewReader("")) })
	probe("generic nil TrackChanges", func() error { _, e := gc.TrackChanges(ctx, "x", ""); return e })
	probe("generic nil Close", func() error { return gc.Close() })
	probe("generic nil StreamRecords", func() error { _, _ = gc.StreamRecords(ctx, "x", sources.QueryOptions{}); return nil })

	var ms *nosql.MemoryDocumentStore
	probe("nosql mem nil Insert", func() error { ms.Insert("x", map[string]any{}); return nil })
	probe("nosql mem nil ListCollections", func() error { _, e := ms.ListCollections(ctx); return e })
	probe("nosql mem nil Find", func() error { _, e := ms.Find(ctx, "x", nil, 0, 0); return e })
	probe("nosql mem nil Changes", func() error { _, e := ms.Changes(ctx, "x", ""); return e })
	probe("nosql mem nil Close", func() error { return ms.Close() })

	var dbe *sqlsource.DBExecutor
	probe("sqldb nil PingContext", func() error { return dbe.PingContext(ctx) })
	probe("sqldb nil QueryRows", func() error { _, e := dbe.QueryRows(ctx, "SELECT 1"); return e })
	probe("sqldb nil Close", func() error { return dbe.Close() })
	dbe2 := &sqlsource.DBExecutor{}
	probe("sqldb empty PingContext", func() error { return dbe2.PingContext(ctx) })
	probe("sqldb empty Close", func() error { return dbe2.Close() })

	var sc *sqlsource.Connector
	probe("sqlconn nil Name", func() error { _ = sc.Name(); return nil })
	probe("sqlconn nil Connect", func() error { return sc.Connect(ctx) })
	probe("sqlconn nil DiscoverSchema", func() error { _, e := sc.DiscoverSchema(ctx); return e })
	probe("sqlconn nil FetchRecords", func() error { _, e := sc.FetchRecords(ctx, "t", sources.QueryOptions{}); return e })
	probe("sqlconn nil TrackChanges", func() error { _, e := sc.TrackChanges(ctx, "t", ""); return e })
	probe("sqlconn nil Close", func() error { return sc.Close() })

	var nc *nosql.Connector
	probe("nosqlconn nil Name", func() error { _ = nc.Name(); return nil })
	probe("nosqlconn nil Connect", func() error { return nc.Connect(ctx) })
	probe("nosqlconn nil DiscoverSchema", func() error { _, e := nc.DiscoverSchema(ctx); return e })
	probe("nosqlconn nil FetchRecords", func() error { _, e := nc.FetchRecords(ctx, "t", sources.QueryOptions{}); return e })
	probe("nosqlconn nil TrackChanges", func() error { _, e := nc.TrackChanges(ctx, "t", ""); return e })
	probe("nosqlconn nil Close", func() error { return nc.Close() })

	var srv *api.Server
	probe("api nil ImportedRoutes", func() error { _ = srv.ImportedRoutes(); return nil })
	probe("api nil AllRoutes", func() error { _ = srv.AllRoutes(); return nil })
	probe("api nil ImportPredefinedRoutes", func() error { return srv.ImportPredefinedRoutes("core") })
	probe("api nil ImportRoutePack", func() error { return srv.ImportRoutePack(nil) })
	probe("api nil ImportRoutesFile", func() error { return srv.ImportRoutesFile("x.yaml") })

	var ad *engine.FHIRAdapter
	probe("adapter nil Validate", func() error { _ = ad.Validate(map[string]any{"resourceType": "Patient"}, ""); return nil })
	probe("adapter nil ToFHIR", func() error { _, e := ad.ToFHIR("p", nil); return e })
	probe("adapter nil FromFHIR", func() error { _, e := ad.FromFHIR("p", nil); return e })
	probe("adapter nil ComposeBundle", func() error { _, _, e := ad.ComposeBundle(engine.BundleOptions{}, nil); return e })
	probe("adapter nil RegisterMapping", func() error { _, e := ad.RegisterMapping([]byte("name: p\n")); return e })
	probe("adapter nil ExportStructureMap", func() error { _, e := ad.ExportStructureMap("p"); return e })
	probe("adapter nil ExchangeBundle", func() error { _, e := ad.ExchangeBundle(ctx, nil); return e })
	probe("adapter nil FetchAndTransform", func() error { _, e := ad.FetchAndTransform(ctx, "p", "t", sources.QueryOptions{}); return e })
	probe("adapter nil CheckGuideUpgrade", func() error { _ = ad.CheckGuideUpgrade(&profiles.ProfileDefinition{}); return nil })
	probe("adapter nil SourceConnector", func() error { _ = ad.SourceConnector(); return nil })
	probe("adapter nil Profiles", func() error { _ = ad.Profiles(); return nil })
	probe("adapter nil Mapper", func() error { _ = ad.Mapper(); return nil })
	probe("adapter nil Validator", func() error { _ = ad.Validator(); return nil })
	probe("adapter nil Terminology", func() error { _ = ad.Terminology(); return nil })
	za := &engine.FHIRAdapter{}
	probe("adapter zero TransformSpec valid", func() error { _, e := za.TransformSpec(spec, map[string]any{"patient_id": "P1"}); return e })
	probe("adapter zero Validate", func() error { _ = za.Validate(map[string]any{"resourceType": "Patient"}, ""); return nil })
	probe("adapter zero ToFHIR", func() error { _, e := za.ToFHIR("p", nil); return e })
	probe("adapter zero ComposeBundle", func() error {
		_, _, e := za.ComposeBundle(engine.BundleOptions{}, []engine.BundleItem{{Resource: map[string]any{"resourceType": "Patient"}}})
		return e
	})

	var rn *verify.Runner
	probe("verify nil RunSuite", func() error { _, e := rn.RunSuite(ctx, &verify.VerifySuite{}); return e })
	r0 := verify.NewRunner(verify.Options{Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})})
	probe("verify zero-handler RunSuite empty", func() error { _, e := r0.RunSuite(ctx, &verify.VerifySuite{}); return e })
	probe("verify nil RunSuite nil suite", func() error { _, e := rn.RunSuite(ctx, nil); return e })
	_ = r0

	// Nil context.Context must not panic either (treated as Background).
	real := newMisuseAdapter(t)
	probe("adapter nil ctx TransformSpecContext", func() error {
		_, e := real.TransformSpecContext(nil, spec, map[string]any{"patient_id": "P1"}) //lint:ignore SA1012 intentional nil-context misuse test
		return e
	})
	probe("adapter nil ctx FromFHIRSpecContext", func() error {
		_, e := real.FromFHIRSpecContext(nil, spec, map[string]any{"resourceType": "Patient", "id": "P1"}, false) //lint:ignore SA1012 intentional nil-context misuse test
		return e
	})
	probe("adapter nil ctx ComposeBundleContext", func() error { _, _, e := real.ComposeBundleContext(nil, engine.BundleOptions{}, nil); return e }) //lint:ignore SA1012 intentional nil-context misuse test
	probe("adapter nil ctx ValidateForGuide", func() error {
		_ = real.ValidateForGuide(nil, profiles.GuideCore, "", "", map[string]any{"resourceType": "Patient"}) //lint:ignore SA1012 intentional nil-context misuse test
		return nil
	})
	probe("adapter nil ctx FetchAndTransform", func() error { _, e := real.FetchAndTransform(nil, "p", "t", sources.QueryOptions{}); return e }) //lint:ignore SA1012 intentional nil-context misuse test
	probe("validator zero nil ctx ValidateContext", func() error {
		_ = (&validation.Validator{}).ValidateContext(nil, profiles.GuideCore, "", "", map[string]any{"resourceType": "Patient"}) //lint:ignore SA1012 intentional nil-context misuse test
		return nil
	})
	probe("verify nil ctx RunSuite", func() error {
		_, e := r0.RunSuite(nil, &verify.VerifySuite{Name: "s", Cases: []verify.TestCase{{Name: "c", RouteID: "nope.nope"}}}) //lint:ignore SA1012 intentional nil-context misuse test
		return e
	})
	probe("exchange nil ctx SubmitBundle", func() error {
		cl := exchange.NewClient(exchange.Config{BaseURL: "ftp://invalid.example"})
		_, e := cl.SubmitBundle(nil, map[string]any{"resourceType": "Bundle"}) //lint:ignore SA1012 intentional nil-context misuse test
		return e
	})
	probe("sql nil ctx OpenContext", func() error {
		_, e := sqlsource.OpenContext(nil, sqlsource.DialectSQLite, ":memory:", "") //lint:ignore SA1012 intentional nil-context misuse test
		return e
	})
	probe("profiles DiffProfiles nil", func() error { _ = profiles.DiffProfiles(nil, nil); return nil })
	probe("profiles CheckDependencies nil guide", func() error { return profiles.CheckDependencies("/tmp", nil) })
	probe("profiles zero PackageManager LoadFromTarGz", func() error {
		_, e := (&profiles.PackageManager{}).LoadFromTarGz(profiles.GuideCore, strings.NewReader(""), "")
		return e
	})
}
