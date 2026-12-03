package tests

import (
	"bytes"
	"context"
	stdsql "database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/villefridus-ii-gitau/kenya-fhir/api"
	"github.com/villefridus-ii-gitau/kenya-fhir/engine"
	"github.com/villefridus-ii-gitau/kenya-fhir/exchange"
	"github.com/villefridus-ii-gitau/kenya-fhir/mapping"
	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
	"github.com/villefridus-ii-gitau/kenya-fhir/sources"
	sqlconn "github.com/villefridus-ii-gitau/kenya-fhir/sources/sql"
	_ "github.com/villefridus-ii-gitau/kenya-fhir/sources/sql/drivers"
	"github.com/villefridus-ii-gitau/kenya-fhir/verify"
)

func seedFullScaleSQLiteDB(t *testing.T) string {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "fullscale_kenya_hospital.db")
	db, err := stdsql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("opening sqlite db: %v", err)
	}
	defer db.Close()

	ddl := `
		CREATE TABLE patients (
			id TEXT NOT NULL,
			patient_id TEXT PRIMARY KEY,
			sha_number TEXT,
			full_name TEXT NOT NULL,
			birth_date TEXT NOT NULL,
			gender TEXT NOT NULL,
			phone TEXT,
			national_id TEXT,
			updated_at TEXT NOT NULL
		);
		CREATE TABLE claims (
			claim_id TEXT PRIMARY KEY,
			patient_id TEXT NOT NULL,
			provider_mfl TEXT NOT NULL,
			claim_type TEXT NOT NULL,
			created_at TEXT NOT NULL,
			coverage_id TEXT NOT NULL,
			total_kes REAL NOT NULL,
			updated_at TEXT NOT NULL
		);
		CREATE TABLE conditions (
			condition_id TEXT PRIMARY KEY,
			patient_id TEXT NOT NULL,
			icd10_code TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);
		CREATE TABLE prescriptions (
			rx_id TEXT PRIMARY KEY,
			patient_id TEXT NOT NULL,
			medication_code TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);
		CREATE TABLE incidents (
			incident_id TEXT PRIMARY KEY,
			patient_id TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);
		CREATE TABLE oncology_claims (
			claim_id TEXT PRIMARY KEY,
			patient_id TEXT NOT NULL,
			provider_mfl TEXT NOT NULL,
			claim_type TEXT NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);
		CREATE TABLE bad_patients (
			patient_id TEXT PRIMARY KEY,
			full_name TEXT,
			birth_date TEXT,
			gender TEXT
		);
		CREATE TABLE partial_patients (
			patient_id TEXT PRIMARY KEY,
			full_name TEXT NOT NULL
		);
	`
	if _, err := db.Exec(ddl); err != nil {
		t.Fatalf("creating dummy tables: %v", err)
	}

	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}

	names := []string{
		"Jane Wanjiku", "John Kamau Mwangi", "Achieng Otieno", "Wanjiru Njoroge",
		"Faith Chebet", "Hassan Mohamed Ali", "Brian Kiprop", "Grace Mutua",
		"Cherono", "David Ochieng",
	}
	genders := []string{"M", "F", "male", "female", "other", "unknown"}
	phoneFormats := []string{"0712%06d", "0110%06d", "254722%06d", "+254733%06d"}

	// 1. Seed 100 patients
	pStmt, err := tx.Prepare(`INSERT INTO patients (id, patient_id, sha_number, full_name, birth_date, gender, phone, national_id, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		t.Fatal(err)
	}
	baseTime := time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC)
	for i := 1; i <= 100; i++ {
		pid := fmt.Sprintf("P%05d", i)
		name := names[(i-1)%len(names)]
		var dob string
		if i%2 == 0 {
			dob = fmt.Sprintf("19%02d-%02d-%02d", 70+(i%30), ((i-1)%12)+1, ((i-1)%28)+1)
		} else {
			dob = fmt.Sprintf("%02d/%02d/19%02d", ((i-1)%28)+1, ((i-1)%12)+1, 70+(i%30))
		}
		gender := genders[(i-1)%len(genders)]
		phone := fmt.Sprintf(phoneFormats[(i-1)%len(phoneFormats)], i)
		natID := fmt.Sprintf("%08d", 20000000+i)
		updated := baseTime.Add(time.Duration(i) * time.Hour).Format(time.RFC3339)
		if _, err := pStmt.Exec(pid, pid, fmt.Sprintf("SHA-%06d", 900000+i), name, dob, gender, phone, natID, updated); err != nil {
			t.Fatal(err)
		}
	}
	_ = pStmt.Close()

	// 2. Seed 50 eClaims
	claimTypes := []string{"inpatient", "outpatient", "pharmacy", "vision", "oral"}
	cStmt, err := tx.Prepare(`INSERT INTO claims (claim_id, patient_id, provider_mfl, claim_type, created_at, coverage_id, total_kes, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 50; i++ {
		cid := fmt.Sprintf("CLM-%04d", i)
		pid := fmt.Sprintf("P%05d", i)
		mfl := fmt.Sprintf("%05d", 13000+i)
		ct := claimTypes[(i-1)%len(claimTypes)]
		ts := baseTime.Add(time.Duration(i) * time.Hour).Format(time.RFC3339)
		cov := fmt.Sprintf("SHA-COV-%04d", i)
		total := 1500.50 + float64(i*250)
		if _, err := cStmt.Exec(cid, pid, mfl, ct, ts, cov, total, ts); err != nil {
			t.Fatal(err)
		}
	}
	_ = cStmt.Close()

	// 3. Seed 50 KPS conditions
	icdCodes := []string{"E11.9", "I10", "B50.9", "J18.9", "J45.9"}
	condStmt, err := tx.Prepare(`INSERT INTO conditions (condition_id, patient_id, icd10_code, updated_at) VALUES (?, ?, ?, ?)`)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 50; i++ {
		ts := baseTime.Add(time.Duration(i) * time.Hour).Format(time.RFC3339)
		if _, err := condStmt.Exec(fmt.Sprintf("COND-%04d", i), fmt.Sprintf("P%05d", i), icdCodes[(i-1)%len(icdCodes)], ts); err != nil {
			t.Fatal(err)
		}
	}
	_ = condStmt.Close()

	// 4. Seed 50 eRx prescriptions
	meds := []string{"METFORMIN-500MG", "AMOXICILLIN-500MG", "ARTEMETHER-LUMEFANTRINE", "AMLODIPINE-5MG", "SALBUTAMOL-100MCG"}
	rxStmt, err := tx.Prepare(`INSERT INTO prescriptions (rx_id, patient_id, medication_code, updated_at) VALUES (?, ?, ?, ?)`)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 50; i++ {
		ts := baseTime.Add(time.Duration(i) * time.Hour).Format(time.RFC3339)
		if _, err := rxStmt.Exec(fmt.Sprintf("RX-%04d", i), fmt.Sprintf("P%05d", i), meds[(i-1)%len(meds)], ts); err != nil {
			t.Fatal(err)
		}
	}
	_ = rxStmt.Close()

	// 5. Seed 40 EMS incidents
	emsStmt, err := tx.Prepare(`INSERT INTO incidents (incident_id, patient_id, updated_at) VALUES (?, ?, ?)`)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 40; i++ {
		ts := baseTime.Add(time.Duration(i) * time.Hour).Format(time.RFC3339)
		if _, err := emsStmt.Exec(fmt.Sprintf("EMS-%04d", i), fmt.Sprintf("P%05d", i), ts); err != nil {
			t.Fatal(err)
		}
	}
	_ = emsStmt.Close()

	// 6. Seed 40 NCCP oncology claims
	nccpStmt, err := tx.Prepare(`INSERT INTO oncology_claims (claim_id, patient_id, provider_mfl, claim_type, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 40; i++ {
		ts := baseTime.Add(time.Duration(i) * time.Hour).Format(time.RFC3339)
		ct := claimTypes[(i-1)%2]
		if _, err := nccpStmt.Exec(fmt.Sprintf("NCCP-%04d", i), fmt.Sprintf("P%05d", i), fmt.Sprintf("%05d", 14000+i), ct, ts, ts); err != nil {
			t.Fatal(err)
		}
	}
	_ = nccpStmt.Close()

	// 7. Seed 4 intentionally invalid patient rows
	badRows := [][]any{
		{"BAD-DATE", "Jane Wanjiku", "2026-02-30", "female"},
		{"BAD-GENDER", "John Kamau", "1990-01-01", "X"},
		{"BAD-NULL-NAME", nil, "1990-01-01", "female"},
		{"BAD-EMPTY-DOB", "Grace Mutua", "", "female"},
	}
	for _, r := range badRows {
		if _, err := tx.Exec(`INSERT INTO bad_patients (patient_id, full_name, birth_date, gender) VALUES (?, ?, ?, ?)`, r...); err != nil {
			t.Fatal(err)
		}
	}

	// 8. Seed 2 partial schema-drift rows
	if _, err := tx.Exec(`INSERT INTO partial_patients (patient_id, full_name) VALUES ('PART-1', 'Jane Wanjiku'), ('PART-2', 'John Kamau')`); err != nil {
		t.Fatal(err)
	}

	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return dbPath
}

func TestFullScaleSQLiteAllGuidesAndSubsystems(t *testing.T) {
	ctx := context.Background()
	dbPath := seedFullScaleSQLiteDB(t)

	// Open real SQLite Mode B connector
	conn, err := sqlconn.Open(sqlconn.DialectSQLite, dbPath, "")
	if err != nil {
		t.Fatalf("sqlconn.Open sqlite failed: %v", err)
	}
	defer conn.Close()

	// 1. Verify Mode B SQLite Connector: DiscoverSchema, FetchRecords, StreamRecords, TrackChanges, SQL safety
	schemas, err := conn.DiscoverSchema(ctx)
	if err != nil {
		t.Fatalf("DiscoverSchema failed: %v", err)
	}
	if len(schemas) != 8 {
		t.Fatalf("expected 8 tables discovered in SQLite, got %d (%+v)", len(schemas), schemas)
	}
	tableNames := make(map[string]sources.TableSchema, len(schemas))
	for _, s := range schemas {
		tableNames[s.Name] = s
	}
	if len(tableNames["patients"].Columns) != 9 {
		t.Fatalf("expected 9 columns on patients, got %+v", tableNames["patients"].Columns)
	}

	// Stream all 100 patients in order using a single database cursor.
	// No Limit: QueryOptions.Limit is now honoured by the cursor path as well.
	ch, errs := conn.StreamRecords(ctx, "patients", sources.QueryOptions{OrderBy: "patient_id"})
	seenPatients := make(map[string]bool)
	for row := range ch {
		seenPatients[fmt.Sprint(row["patient_id"])] = true
	}
	if err := <-errs; err != nil {
		t.Fatalf("StreamRecords failed: %v", err)
	}
	if len(seenPatients) != 100 {
		t.Fatalf("expected 100 unique streamed patients, got %d", len(seenPatients))
	}

	// TrackChanges watermark after hour 90 -> rows 91..100 (10 changes)
	watermark := time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC).Add(90 * time.Hour).Format(time.RFC3339)
	changes, err := conn.TrackChanges(ctx, "patients", watermark)
	if err != nil || len(changes) != 10 {
		t.Fatalf("expected 10 incremental changes after %s, got %d err=%v", watermark, len(changes), err)
	}

	// SQL injection guard
	if _, err := conn.FetchRecords(ctx, "patients; DROP TABLE patients", sources.QueryOptions{}); err == nil {
		t.Fatalf("expected SQL identifier guard to reject unsafe table name")
	}

	// 2. Spin up mock HIE/SHA endpoint (returns 503 on first call to test retry + idempotency + PHI redaction)
	var hieCalls atomic.Int32
	var mu sync.Mutex
	var idemKeys []string
	hieSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hieCalls.Add(1)
		mu.Lock()
		idemKeys = append(idemKeys, r.Header.Get("X-Idempotency-Key"))
		mu.Unlock()
		if n == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"issue":"temporary busy"}`))
			return
		}
		w.Header().Set("Content-Type", "application/fhir+json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{"resourceType": "Bundle", "type": "transaction-response"})
	}))
	defer hieSrv.Close()

	// 3. Configure Adapter + Mount Predefined & Custom Routes onto http.ServeMux under /api/fhir
	sandboxExchange := exchange.NewClient(exchange.Config{
		BaseURL:         hieSrv.URL,
		Stage:           exchange.StageSandbox,
		FacilityMFLCode: "13080",
		MaxRetries:      2,
		InitialBackoff:  5 * time.Millisecond,
	})
	adapter, err := engine.NewAdapter(engine.Config{
		Guide:           profiles.GuideCore,
		Version:         "1.0.0",
		MappingsDir:     filepath.Join("..", "examples", "mappings"),
		SourceConnector: conn,
		ExchangeClient:  sandboxExchange,
	})
	if err != nil {
		t.Fatalf("NewAdapter failed: %v", err)
	}

	mux := http.NewServeMux()
	srv, err := api.Mount(mux, adapter, api.MountOptions{
		Prefix:                  "/api/fhir",
		AllowSourceVerification: true,
		PredefinedGuides:        []string{"all"},
		RoutesFile:              filepath.Join("..", "examples", "routes", "kenya_hospital_routes.yaml"),
	})
	if err != nil {
		t.Fatalf("api.Mount failed: %v", err)
	}
	if got := len(srv.ImportedRoutes()); got != 16 {
		t.Fatalf("expected 16 imported routes (13 predefined + 3 custom), got %d", got)
	}

	liveSrv := httptest.NewServer(mux)
	defer liveSrv.Close()
	apiBase := liveSrv.URL + "/api/fhir"

	// Verify /v1/routes, smart 404 typo suggestion, and 405 allowed_methods against live server
	resp, err := http.Get(apiBase + "/v1/routes")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/routes failed: err=%v resp=%+v", err, resp)
	}
	_ = resp.Body.Close()

	typoResp, err := http.Post(apiBase+"/v1/core/patints", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	typoBytes, _ := io.ReadAll(typoResp.Body)
	_ = typoResp.Body.Close()
	if typoResp.StatusCode != http.StatusNotFound || !bytes.Contains(typoBytes, []byte(`"/v1/core/patients"`)) {
		t.Fatalf("expected 404 suggestion /v1/core/patients, got %d %s", typoResp.StatusCode, string(typoBytes))
	}

	methodResp, err := http.Get(apiBase + "/v1/core/patients")
	if err != nil {
		t.Fatal(err)
	}
	_ = methodResp.Body.Close()
	if methodResp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 on GET /v1/core/patients, got %d", methodResp.StatusCode)
	}

	// Exercise the same startup path used by a service with --warm-guides all.
	for _, guide := range adapter.Profiles().ListGuides() {
		if err := adapter.Validator().PrepareGuide(ctx, guide.ID, guide.Version); err != nil {
			t.Fatal(err)
		}
	}
	// The five domain tables contain sparse records. Their mapped fields must round-trip,
	// and missing clinical facts must fail the published profile.
	validTrue := true
	validFalse := false
	runner := verify.NewRunner(verify.Options{
		BaseURL: apiBase,
		Adapter: adapter,
		Routes:  srv.AllRoutes(),
	})

	fullSuite := &verify.VerifySuite{
		Name:     "fullscale-sqlite-all-6-guides",
		Database: &verify.DatabaseConfig{Dialect: "sqlite", DSN: dbPath},
		Cases: []verify.TestCase{
			{
				Name:    "Kenya Core: 100 SQLite patients",
				RouteID: "core.patient.to_fhir",
				Table:   "patients",
				OrderBy: "patient_id",
				Expect: verify.Expectation{
					StatusCode:    http.StatusOK,
					FHIRValid:     &validTrue,
					ResourceType:  "Patient",
					ProfileURL:    "https://fhir.dha.go.ke/core/StructureDefinition/kenya-core-patient",
					RequiredPaths: []string{"resource.id", "resource.name[0].family", "resource.name[0].given[0]", "resource.birthDate"},
					Equals: map[string]any{
						"resource.id":                          "{{patient_id}}",
						"resource.identifier[shaNumber].value": "{{sha_number}}",
					},
					RoundTrip:      true,
					ReverseRouteID: "core.patient.from_fhir",
				},
			},
			{
				Name:    "Kenya eClaims: 50 SQLite claims",
				RouteID: "eclaims.claim.to_fhir",
				Table:   "claims",
				OrderBy: "claim_id",
				Expect: verify.Expectation{
					StatusCode:         http.StatusOK,
					FHIRValid:          &validFalse,
					ExpectedErrorCodes: []string{"REQUIRED_FIELD_MISSING"},
					ResourceType:       "Claim",
					ProfileURL:         "https://fhir.dha.go.ke/claims/StructureDefinition/ke-eclaims-claim",
					Equals: map[string]any{
						"resource.id":                "{{claim_id}}",
						"resource.patient.reference": "Patient/{{patient_id}}",
					},
					RoundTrip: true,
				},
			},
			{
				Name:    "Kenya Patient Summary: 50 SQLite conditions",
				RouteID: "kps.condition.to_fhir",
				Table:   "conditions",
				OrderBy: "condition_id",
				Expect: verify.Expectation{
					StatusCode:         http.StatusOK,
					FHIRValid:          &validFalse,
					ExpectedErrorCodes: []string{"REQUIRED_FIELD_MISSING"},
					ResourceType:       "Condition",
					ProfileURL:         "https://fhir.dha.go.ke/kps/StructureDefinition/ke-kps-condition",
					Equals: map[string]any{
						"resource.id":                "{{condition_id}}",
						"resource.subject.reference": "Patient/{{patient_id}}",
					},
					RoundTrip: true,
				},
			},
			{
				Name:    "Kenya ePrescription: 50 SQLite prescriptions",
				RouteID: "erx.medication_request.to_fhir",
				Table:   "prescriptions",
				OrderBy: "rx_id",
				Expect: verify.Expectation{
					StatusCode:         http.StatusOK,
					FHIRValid:          &validFalse,
					ExpectedErrorCodes: []string{"REQUIRED_FIELD_MISSING"},
					ResourceType:       "MedicationRequest",
					ProfileURL:         "https://fhir.dha.go.ke/erx/StructureDefinition/ke-medication-request",
					Equals: map[string]any{
						"resource.id":                "{{rx_id}}",
						"resource.subject.reference": "Patient/{{patient_id}}",
					},
					RoundTrip: true,
				},
			},
			{
				Name:    "Kenya EMS: 40 SQLite incidents",
				RouteID: "ems.incident.to_fhir",
				Table:   "incidents",
				OrderBy: "incident_id",
				Expect: verify.Expectation{
					StatusCode:         http.StatusOK,
					FHIRValid:          &validFalse,
					ExpectedErrorCodes: []string{"REQUIRED_FIELD_MISSING"},
					ResourceType:       "Encounter",
					ProfileURL:         "https://fhir.dha.go.ke/ems/StructureDefinition/em-incident-encounter",
					Equals: map[string]any{
						"resource.id":                "{{incident_id}}",
						"resource.subject.reference": "Patient/{{patient_id}}",
					},
					RoundTrip: true,
				},
			},
			{
				Name:    "Kenya NCCP Oncology: 40 SQLite oncology claims",
				RouteID: "nccp.oncology_claim.to_fhir",
				Table:   "oncology_claims",
				OrderBy: "claim_id",
				Expect: verify.Expectation{
					StatusCode:         http.StatusOK,
					FHIRValid:          &validFalse,
					ExpectedErrorCodes: []string{"REQUIRED_FIELD_MISSING"},
					ResourceType:       "Claim",
					ProfileURL:         "https://fhir.dha.go.ke/nccp/StructureDefinition/nccp-oncology-claim",
					Equals: map[string]any{
						"resource.id":                "{{claim_id}}",
						"resource.patient.reference": "Patient/{{patient_id}}",
					},
					RoundTrip: true,
				},
			},
			{
				Name:    "Custom Hospital Route Pack: 10 SQLite patients",
				RouteID: "hospital.patients.ingest",
				Table:   "patients",
				OrderBy: "patient_id",
				Limit:   10,
				Expect: verify.Expectation{
					StatusCode:     http.StatusOK,
					FHIRValid:      &validTrue,
					ResourceType:   "Patient",
					RoundTrip:      true,
					ReverseRouteID: "hospital.patients.reverse",
				},
			},
		},
	}

	fullReport, err := runner.RunSuite(ctx, fullSuite)
	if err != nil {
		t.Fatalf("full-scale RunSuite failed: %v", err)
	}
	if !fullReport.Passed || fullReport.TotalRecords != 340 || fullReport.PassedRecords != 340 || fullReport.FailedRecords != 0 {
		t.Fatalf("expected 340/340 records to pass across all 6 guides + custom route, got:\n%s", fullReport.FormatText())
	}

	// 5. Verify bad_patients & partial_patients produce clear diagnostics & schema warnings
	diagReport, err := runner.RunSuite(ctx, &verify.VerifySuite{
		Name:     "fullscale-sqlite-error-diagnostics",
		Database: &verify.DatabaseConfig{Dialect: "sqlite", DSN: dbPath},
		Cases: []verify.TestCase{
			{
				Name:    "Bad patient rows",
				RouteID: "core.patient.to_fhir",
				Table:   "bad_patients",
				OrderBy: "patient_id",
				Expect:  verify.Expectation{StatusCode: http.StatusOK, FHIRValid: &validTrue, ResourceType: "Patient"},
			},
			{
				Name:    "Partial schema-drift table",
				RouteID: "core.patient.to_fhir",
				Table:   "partial_patients",
				Expect:  verify.Expectation{StatusCode: http.StatusOK, FHIRValid: &validTrue, ResourceType: "Patient"},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if diagReport.Passed || diagReport.FailedRecords != 6 {
		t.Fatalf("expected 6 failed records across bad_patients(4) + partial_patients(2), got:\n%s", diagReport.FormatText())
	}
	diagText := diagReport.FormatText()
	for _, want := range []string{"BAD-DATE", "BAD-GENDER", "BAD-NULL-NAME", "BAD-EMPTY-DOB", "SCHEMA WARNING", "REQUIRED_FIELD_MISSING"} {
		if !strings.Contains(diagText, want) {
			t.Fatalf("expected %q in diagnostic report, got:\n%s", want, diagText)
		}
	}

	// 6. Call POST /v1/verify/run over HTTP using the server's attached Mode B SQLite connector
	httpVerifyPayload := `{
		"name": "http-mode-b-sqlite-verify",
		"cases": [{
			"name": "Server-side SQLite patients",
			"route_id": "core.patient.to_fhir",
			"table": "patients",
			"limit": 10,
			"expect": {"status_code": 200, "fhir_valid": true, "resource_type": "Patient", "round_trip": true}
		}]
	}`
	vResp, err := http.Post(apiBase+"/v1/verify/run", "application/json", strings.NewReader(httpVerifyPayload))
	if err != nil {
		t.Fatal(err)
	}
	var httpReport verify.VerificationReport
	_ = json.NewDecoder(vResp.Body).Decode(&httpReport)
	_ = vResp.Body.Close()
	if vResp.StatusCode != http.StatusOK || !httpReport.Passed || httpReport.PassedRecords != 10 {
		t.Fatalf("HTTP /v1/verify/run failed: status=%d report=%+v", vResp.StatusCode, httpReport)
	}

	// 7. Mode B FetchAndTransform -> ComposeBundle -> Validate -> Stage-gated ExchangeBundle
	fetched, err := adapter.FetchAndTransform(ctx, "patient_mapping", "patients", sources.QueryOptions{Limit: 5, OrderBy: "patient_id"})
	if err != nil || len(fetched) != 5 {
		t.Fatalf("FetchAndTransform failed: err=%v len=%d", err, len(fetched))
	}
	items := make([]engine.BundleItem, 0, len(fetched))
	for _, f := range fetched {
		items = append(items, engine.BundleItem{Resource: f.Resource})
	}
	bundle, bVal, err := adapter.ComposeBundle(engine.BundleOptions{Type: "transaction", UseUUIDs: true, ResolveRefs: true}, items)
	if err != nil || !bVal.Valid {
		t.Fatalf("ComposeBundle failed: err=%v issues=%+v", err, bVal.Issues)
	}

	// Production exchange must block without certification
	prodClient := exchange.NewClient(exchange.Config{BaseURL: hieSrv.URL, Stage: exchange.StageProduction})
	if _, err := prodClient.SubmitBundle(ctx, bundle); !errors.Is(err, exchange.ErrCertificationRequired) {
		t.Fatalf("expected ErrCertificationRequired in production stage, got %v", err)
	}

	// Sandbox exchange retries 503 with identical idempotency key and redacts PHI in audit log
	exResp, err := adapter.ExchangeBundle(ctx, bundle)
	if err != nil || exResp.StatusCode != http.StatusOK || hieCalls.Load() != 2 {
		t.Fatalf("ExchangeBundle failed: err=%v resp=%+v calls=%d", err, exResp, hieCalls.Load())
	}
	if len(idemKeys) != 2 || idemKeys[0] == "" || idemKeys[0] != idemKeys[1] {
		t.Fatalf("expected identical idempotency key across retry, got %v", idemKeys)
	}
	if strings.Contains(exResp.Audit.RedactedDigest, "Jane Wanjiku") || strings.Contains(exResp.Audit.RedactedDigest, "P00001") {
		t.Fatalf("audit digest leaked PHI: %s", exResp.Audit.RedactedDigest)
	}

	// 8. StructureMap HTTP round-trip & guide upgrade check
	smResp, err := http.Get(apiBase + "/v1/structuremap?mapping=patient_mapping")
	if err != nil || smResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/structuremap failed: err=%v resp=%+v", err, smResp)
	}
	var smDoc map[string]any
	_ = json.NewDecoder(smResp.Body).Decode(&smDoc)
	_ = smResp.Body.Close()
	if _, err := mapping.ImportStructureMap(smDoc); err != nil {
		t.Fatalf("ImportStructureMap from live API failed: %v", err)
	}
	impacts := adapter.CheckGuideUpgrade(&profiles.ProfileDefinition{
		ID:           "kenya-core-patient",
		Guide:        profiles.GuideCore,
		ResourceType: "Patient",
		Elements:     map[string]profiles.ElementConstraint{"Patient.telecom": {Path: "Patient.telecom", Min: 1, Max: "*"}},
	})
	if len(impacts) == 0 {
		t.Fatalf("expected CheckGuideUpgrade to flag affected patient mappings")
	}
}
