// Command routes_and_db_verify demonstrates:
//  1. Creating and seeding a real SQLite database (with valid rows and one invalid row)
//  2. Importing predefined Kenya DHA routes onto an http.ServeMux under /api/fhir
//  3. Running verify.Runner against the database + mounted HTTP routes
//  4. Printing a clear verification report showing PASS results and exact error diagnostics
package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"

	kenyafhir "github.com/villefridus-ii-gitau/kenya-fhir/sdk/go"
	_ "github.com/villefridus-ii-gitau/kenya-fhir/sources/sql/drivers"
	"github.com/villefridus-ii-gitau/kenya-fhir/verify"
)

func main() {
	ctx := context.Background()
	tmpDir, err := os.MkdirTemp("", "kenya-fhir-demo-*")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)
	dbPath := filepath.Join(tmpDir, "kenya_hospital_demo.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	_, err = db.Exec(`
		DROP TABLE IF EXISTS patients;
		CREATE TABLE patients (
			patient_id TEXT PRIMARY KEY,
			sha_number TEXT,
			full_name TEXT NOT NULL,
			birth_date TEXT NOT NULL,
			gender TEXT NOT NULL,
			phone TEXT,
			national_id TEXT
		);
		INSERT INTO patients (patient_id, sha_number, full_name, birth_date, gender, phone, national_id) VALUES
			('P10023', 'SHA-900123', 'Jane Wanjiku', '1995-06-10', 'female', '0712345678', '32109876'),
			('P10024', 'SHA-900124', 'John Kamau', '1988-01-05', 'male', '0722111222', '28901234'),
			('P10099', 'SHA-900199', 'BadDateRow', '2026-02-30', 'X', '0700000000', '11111111');
	`)
	if err != nil {
		log.Fatal(err)
	}

	// 1. Initialize adapter and mount predefined routes under /api/fhir
	adapter, err := kenyafhir.NewAdapter(kenyafhir.Config{
		Guide:       kenyafhir.GuideCore,
		Version:     "1.0.0",
		MappingsDir: "./examples/mappings",
	})
	if err != nil {
		log.Fatal(err)
	}

	mux := http.NewServeMux()
	srv, err := kenyafhir.MountRoutes(mux, adapter, kenyafhir.MountOptions{
		Prefix:           "/api/fhir",
		PredefinedGuides: []string{"all"},
	})
	if err != nil {
		log.Fatal(err)
	}

	httpSrv := httptest.NewServer(mux)
	defer httpSrv.Close()
	fmt.Printf("Mounted %d predefined Kenya DHA routes at %s/api/fhir\n\n", len(srv.ImportedRoutes()), httpSrv.URL)

	// 2. Run verification suite against the SQLite DB and mounted routes
	validTrue := true
	runner := kenyafhir.NewVerifier(verify.Options{
		BaseURL: httpSrv.URL + "/api/fhir",
		Adapter: adapter,
		Routes:  srv.AllRoutes(),
	})

	// First verify only the 2 valid rows (expect PASS)
	passReport, err := runner.RunSuite(ctx, &verify.VerifySuite{
		Name:     "sqlite-valid-patients",
		Database: &verify.DatabaseConfig{Dialect: "sqlite", DSN: dbPath},
		Cases: []verify.TestCase{
			{
				Name:    "Valid SQLite patients -> Kenya Core Patient",
				RouteID: "core.patient.to_fhir",
				Table:   "patients",
				Filters: map[string]any{"patient_id": "P10023"},
				Expect: verify.Expectation{
					StatusCode:    http.StatusOK,
					FHIRValid:     &validTrue,
					ResourceType:  "Patient",
					RequiredPaths: []string{"resource.id", "resource.name[0].family"},
					Equals:        map[string]any{"resource.identifier[shaNumber].value": "{{sha_number}}"},
					RoundTrip:     true,
				},
			},
		},
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(passReport.FormatText())

	// Next run against all 3 rows (including bad row P10099) to see clear failure diagnostics
	allReport, err := runner.RunSuite(ctx, &verify.VerifySuite{
		Name:     "sqlite-all-patients-diagnostics",
		Database: &verify.DatabaseConfig{Dialect: "sqlite", DSN: dbPath},
		Cases: []verify.TestCase{
			{
				Name:    "All SQLite patients (includes intentionally bad row P10099)",
				RouteID: "core.patient.to_fhir",
				Table:   "patients",
				OrderBy: "patient_id",
				Expect: verify.Expectation{
					StatusCode:   http.StatusOK,
					FHIRValid:    &validTrue,
					ResourceType: "Patient",
				},
			},
		},
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(allReport.FormatText())
}
