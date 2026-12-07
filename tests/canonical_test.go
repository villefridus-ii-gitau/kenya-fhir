package tests

import (
	"context"
	"strings"
	"testing"

	kenyafhir "github.com/villefridus-ii-gitau/kenya-fhir"
	"github.com/villefridus-ii-gitau/kenya-fhir/engine"
	"github.com/villefridus-ii-gitau/kenya-fhir/exchange"
	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
	"github.com/villefridus-ii-gitau/kenya-fhir/sources"
	"github.com/villefridus-ii-gitau/kenya-fhir/sources/nosql"
	sqlsource "github.com/villefridus-ii-gitau/kenya-fhir/sources/sql"
)

// Versions spelled "v1.0.0" or with stray whitespace must match the installed
// guide version everywhere a version is accepted.
func TestVersionSpellingVariantsAccepted(t *testing.T) {
	for _, version := range []string{"v1.0.0", "V1.0.0", " 1.0.0 "} {
		if _, err := engine.NewAdapter(engine.Config{Guide: profiles.GuideCore, Version: version}); err != nil {
			t.Errorf("version %q: NewAdapter: %v", version, err)
		}
		res, err := kenyafhir.Transform([]byte(`
name: p
guide: core
version: "`+version+`"
resource: Patient
fields:
  patient_id:
    target: id
`), map[string]any{"patient_id": "P1"})
		if err != nil {
			t.Errorf("version %q: Transform: %v", version, err)
			continue
		}
		if res.Resource["resourceType"] != "Patient" {
			t.Errorf("version %q: unexpected resourceType %v", version, res.Resource["resourceType"])
		}
	}
	// A genuinely different version still fails.
	if _, err := engine.NewAdapter(engine.Config{Guide: profiles.GuideCore, Version: "1.0"}); err == nil {
		t.Error("version 1.0 against installed 1.0.0: expected error")
	}
}

// A lower-case resource name must be emitted with the canonical FHIR casing,
// and a resource that disagrees with the named profile must be rejected
// instead of producing a mismatched resource.
func TestResourceTypeCanonicalisedAndMismatchRejected(t *testing.T) {
	res, err := kenyafhir.Transform([]byte(`
name: p
guide: core
resource: patient
fields:
  patient_id:
    target: id
`), map[string]any{"patient_id": "P1"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Resource["resourceType"] != "Patient" {
		t.Fatalf("resourceType = %v, want Patient", res.Resource["resourceType"])
	}

	_, err = kenyafhir.Transform([]byte(`
name: p
guide: core
resource: Observation
profile: kenya-core-patient
fields:
  patient_id:
    target: id
`), map[string]any{"patient_id": "P1"})
	if err == nil || !strings.Contains(err.Error(), "profile") {
		t.Fatalf("resource/profile mismatch: got %v", err)
	}
}

// Stage casing must be canonicalized before the production gate: "Production"
// without attestation must hit the certification block (fail closed), not an
// "unknown stage" pass, and " Sandbox " must behave as sandbox.
func TestExchangeStageCasingCanonicalised(t *testing.T) {
	client := exchange.NewClient(exchange.Config{
		BaseURL: "https://hie.example.go.ke/fhir",
		Stage:   exchange.EnvironmentStage("Production"),
	})
	if client.Stage() != exchange.StageProduction {
		t.Fatalf("stage = %q, want production", client.Stage())
	}
	_, err := client.SubmitBundle(context.Background(), map[string]any{"resourceType": "Bundle"})
	if !strings.Contains(err.Error(), "certification") {
		t.Fatalf("capital Production without attestation: got %v", err)
	}

	sandbox := exchange.NewClient(exchange.Config{
		BaseURL: "http://127.0.0.1:9/fhir",
		Stage:   exchange.EnvironmentStage(" Sandbox "),
	})
	if sandbox.Stage() != exchange.StageSandbox {
		t.Fatalf("stage = %q, want sandbox", sandbox.Stage())
	}
}

type capturingExecutor struct{ query string }

func (*capturingExecutor) PingContext(context.Context) error { return nil }
func (e *capturingExecutor) QueryRows(_ context.Context, query string, _ ...any) ([]map[string]any, error) {
	e.query = query
	return nil, nil
}
func (*capturingExecutor) Close() error { return nil }

// Dialect spellings must canonicalize (aliases/case) so quoting and
// placeholders match the real database, and typos must error with a hint
// instead of generating wrongly-quoted SQL.
func TestSQLDialectCanonicalisation(t *testing.T) {
	ctx := context.Background()

	mysqlExec := &capturingExecutor{}
	mysql := sqlsource.NewConnector(sqlsource.Dialect("MySQL"), "", mysqlExec)
	if _, err := mysql.FetchRecords(ctx, "patients", sources.QueryOptions{}); err != nil {
		t.Fatalf("MySQL dialect: %v", err)
	}
	if !strings.Contains(mysqlExec.query, "`patients`") {
		t.Errorf("MySQL quoting lost after canonicalisation: %s", mysqlExec.query)
	}

	pgExec := &capturingExecutor{}
	pg := sqlsource.NewConnector(sqlsource.Dialect("postgresql"), "public", pgExec)
	if _, err := pg.FetchRecords(ctx, "patients", sources.QueryOptions{Filters: map[string]any{"id": "P1"}}); err != nil {
		t.Fatalf("postgresql alias: %v", err)
	}
	if !strings.Contains(pgExec.query, "$1") {
		t.Errorf("postgres placeholder lost after alias canonicalisation: %s", pgExec.query)
	}

	typo := sqlsource.NewConnector(sqlsource.Dialect("postgre"), "", &capturingExecutor{})
	if _, err := typo.FetchRecords(ctx, "patients", sources.QueryOptions{}); err == nil || !strings.Contains(err.Error(), "did you mean") {
		t.Errorf("misspelled dialect: got %v", err)
	}

	empty := sqlsource.NewConnector(sqlsource.Dialect(""), "", &capturingExecutor{})
	if err := empty.Connect(ctx); err == nil || !strings.Contains(err.Error(), "required") {
		t.Errorf("empty dialect: got %v", err)
	}

	if _, err := sqlsource.Open(sqlsource.Dialect("sqlite3"), ":memory:", ""); err != nil {
		// Opening may fail for missing drivers in some environments, but the
		// dialect itself must be recognized; only type-check the error path.
		if strings.Contains(err.Error(), "unknown SQL dialect") {
			t.Errorf("sqlite3 alias not recognized by Open: %v", err)
		}
	}
}

func TestNoSQLDriverNameCanonicalised(t *testing.T) {
	c := nosql.NewConnector(" Mongo ", nosql.NewMemoryDocumentStore())
	if c.Name() != "nosql:mongodb" {
		t.Fatalf("driver name = %q, want nosql:mongodb", c.Name())
	}
	c = nosql.NewConnector("MongoDB", nosql.NewMemoryDocumentStore())
	if c.Name() != "nosql:mongodb" {
		t.Fatalf("driver name = %q, want nosql:mongodb", c.Name())
	}
}
