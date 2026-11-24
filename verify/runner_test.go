package verify_test

import (
	"context"
	"database/sql"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kenya-fhir/kenya-fhir/api"
	"github.com/kenya-fhir/kenya-fhir/engine"
	"github.com/kenya-fhir/kenya-fhir/profiles"
	_ "github.com/kenya-fhir/kenya-fhir/sources/sql/drivers"
	"github.com/kenya-fhir/kenya-fhir/verify"
)

func seedSQLiteTestDB(t *testing.T) string {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "hospital.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	_, err = db.Exec(`
		CREATE TABLE patients (
			patient_id TEXT PRIMARY KEY,
			full_name TEXT NOT NULL,
			birth_date TEXT NOT NULL,
			gender TEXT NOT NULL,
			phone TEXT,
			national_id TEXT
		);
		INSERT INTO patients (patient_id, full_name, birth_date, gender, phone, national_id) VALUES
			('P10023', 'Jane Wanjiku', '1995-06-10', 'female', '0712345678', '32109876'),
			('P10024', 'John Kamau', '1988-01-05', 'male', '0722111222', '28901234');

		CREATE TABLE bad_patients (
			patient_id TEXT PRIMARY KEY,
			full_name TEXT NOT NULL,
			birth_date TEXT NOT NULL,
			gender TEXT NOT NULL
		);
		INSERT INTO bad_patients (patient_id, full_name, birth_date, gender) VALUES
			('P10099', 'SingleName', '2026-02-30', 'X');

		CREATE TABLE conditions (
			condition_id TEXT PRIMARY KEY,
			patient_id TEXT NOT NULL,
			icd10_code TEXT NOT NULL
		);
		INSERT INTO conditions (condition_id, patient_id, icd10_code) VALUES
			('COND-1', 'P10023', 'E11.9');

		CREATE TABLE partial_patients (
			patient_id TEXT PRIMARY KEY
		);
		INSERT INTO partial_patients (patient_id) VALUES ('P-PARTIAL');
	`)
	if err != nil {
		t.Fatal(err)
	}
	return dbPath
}

func setupTestServer(t *testing.T) (*engine.FHIRAdapter, *api.Server) {
	t.Helper()
	adapter, err := engine.NewAdapter(engine.Config{
		Guide:       profiles.GuideCore,
		Version:     "1.0.0",
		MappingsDir: filepath.Join("..", "examples", "mappings"),
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := api.NewServer(adapter)
	if err := srv.ImportPredefinedRoutes("all"); err != nil {
		t.Fatal(err)
	}
	return adapter, srv
}

func TestVerifyRunnerAgainstRealSQLiteAndPredefinedRoutes(t *testing.T) {
	ctx := context.Background()
	dbPath := seedSQLiteTestDB(t)
	adapter, srv := setupTestServer(t)

	runner := verify.NewRunner(verify.Options{
		Handler: srv,
		Adapter: adapter,
		Routes:  srv.AllRoutes(),
	})

	validTrue := true
	validFalse := false
	suite := &verify.VerifySuite{
		Name: "sqlite-e2e-suite",
		Database: &verify.DatabaseConfig{
			Dialect: "sqlite",
			DSN:     dbPath,
		},
		Cases: []verify.TestCase{
			{
				Name:    "SQLite patients -> Kenya Core Patient",
				RouteID: "core.patient.to_fhir",
				Table:   "patients",
				OrderBy: "patient_id",
				Expect: verify.Expectation{
					StatusCode:    http.StatusOK,
					FHIRValid:     &validTrue,
					ResourceType:  "Patient",
					ProfileURL:    "https://fhir.dha.go.ke/core/StructureDefinition/kenya-core-patient",
					RequiredPaths: []string{"resource.id", "resource.name[0].family", "resource.name[0].given[0]"},
					Equals: map[string]any{
						"resource.id":                            "{{patient_id}}",
						"resource.identifier[shaNumber].value": "{{patient_id}}",
						"resource.gender":                        "{{gender}}",
					},
					RoundTrip:      true,
					ReverseRouteID: "core.patient.from_fhir",
				},
			},
			{
				Name:    "SQLite conditions -> Kenya Patient Summary Condition",
				RouteID: "kps.condition.to_fhir",
				Table:   "conditions",
				Expect: verify.Expectation{
					StatusCode:   http.StatusOK,
					FHIRValid:    &validFalse,
					ExpectedErrorCodes: []string{"REQUIRED_FIELD_MISSING"},
					ResourceType: "Condition",
					Equals: map[string]any{
						"resource.id":                "{{condition_id}}",
						"resource.subject.reference": "Patient/{{patient_id}}",
					},
				},
			},
			{
				Name:    "Negative test: invalid patient payload reports expected error codes",
				RouteID: "core.patient.validate",
				Records: []map[string]any{
					{
						"resourceType": "Patient",
						"meta":         map[string]any{"profile": []any{"https://fhir.dha.go.ke/core/StructureDefinition/kenya-core-patient"}},
						"gender":       "F",
						"birthDate":    "2026-02-30",
					},
				},
				Expect: verify.Expectation{
					StatusCode:         http.StatusOK,
					FHIRValid:          &validFalse,
					ExpectedErrorCodes: []string{"REQUIRED_FIELD_MISSING", "TERMINOLOGY_BINDING_ERROR", "INVALID_DATE_FORMAT"},
				},
			},
		},
	}

	report, err := runner.RunSuite(ctx, suite)
	if err != nil {
		t.Fatalf("RunSuite failed: %v", err)
	}
	if !report.Passed || report.TotalRecords != 4 || report.FailedRecords != 0 {
		t.Fatalf("expected all 4 records to pass, got:\n%s", report.FormatText())
	}
}

func TestVerifyRunnerFailureMessagesAndSchemaWarnings(t *testing.T) {
	ctx := context.Background()
	dbPath := seedSQLiteTestDB(t)
	adapter, srv := setupTestServer(t)

	runner := verify.NewRunner(verify.Options{
		Handler: srv,
		Adapter: adapter,
		Routes:  srv.AllRoutes(),
	})

	validTrue := true
	report, err := runner.RunSuite(ctx, &verify.VerifySuite{
		Name: "failing-rows-and-schema-warnings",
		Database: &verify.DatabaseConfig{
			Dialect: "sqlite",
			DSN:     dbPath,
		},
		Cases: []verify.TestCase{
			{
				Name:    "Bad SQLite rows",
				RouteID: "core.patient.to_fhir",
				Table:   "bad_patients",
				Expect: verify.Expectation{
					StatusCode:   http.StatusOK,
					FHIRValid:    &validTrue,
					ResourceType: "Patient",
				},
			},
			{
				Name:    "Partial schema table",
				RouteID: "core.patient.to_fhir",
				Table:   "partial_patients",
				Expect: verify.Expectation{
					StatusCode: http.StatusOK,
					FHIRValid:  &validTrue,
				},
			},
			{
				Name:    "Unknown route ID",
				RouteID: "does.not.exist",
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Passed {
		t.Fatalf("expected report to fail")
	}

	text := report.FormatText()
	// Verify actionable diagnostics appear in formatted report:
	// 1. unmapped concept code HTTP 422 / assertion failure on bad_patients
	// 2. schema warning for missing columns in partial_patients
	// 3. unknown route_id listing available routes
	for _, want := range []string{"[FAIL]", "SCHEMA WARNING", "CASE ERROR", "unknown route_id", "core.patient.to_fhir"} {
		if !strings.Contains(text, want) {
			t.Fatalf("expected %q in formatted report, got:\n%s", want, text)
		}
	}
}

func TestVerifyRunnerCSVQuickAndSuiteFile(t *testing.T) {
	ctx := context.Background()
	adapter, srv := setupTestServer(t)

	runner := verify.NewRunner(verify.Options{
		Handler: srv,
		Adapter: adapter,
		Routes:  srv.AllRoutes(),
	})

	suite, err := verify.LoadSuiteFile(filepath.Join("..", "examples", "verify", "hospital_suite.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	suite.Database.DataFile = filepath.Join("..", "examples", "data", "patients.csv")

	report, err := runner.RunSuite(ctx, suite)
	if err != nil {
		t.Fatal(err)
	}
	if !report.Passed || report.TotalRecords != 3 {
		t.Fatalf("expected hospital_suite.yaml to pass with 3 records, got:\n%s", report.FormatText())
	}
}
