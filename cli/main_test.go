package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/kenya-fhir/kenya-fhir/sources/sql/drivers"
)

func buildCLIBinary(t *testing.T) string {
	t.Helper()
	binPath := filepath.Join(t.TempDir(), "kenya-fhir")
	cmd := exec.Command("go", "build", "-o", binPath, ".")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("building CLI failed: %v\n%s", err, string(out))
	}
	return binPath
}

func TestCLISubcommands(t *testing.T) {
	binPath := buildCLIBinary(t)
	repoRoot, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}

	runCLI := func(args ...string) (string, int) {
		cmd := exec.Command(binPath, args...)
		cmd.Dir = repoRoot
		out, err := cmd.CombinedOutput()
		if err == nil {
			return string(out), 0
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return string(out), exitErr.ExitCode()
		}
		t.Fatalf("running CLI %v failed unexpectedly: %v", args, err)
		return "", -1
	}

	// guides
	out, code := runCLI("guides")
	if code != 0 || !strings.Contains(out, `"ke.fhir.core"`) || !strings.Contains(out, `"ke.fhir.eprescription"`) {
		t.Fatalf("guides failed (code=%d): %s", code, out)
	}

	// profiles
	out, code = runCLI("profiles", "--guide", "eclaims")
	if code != 0 || !strings.Contains(out, "ke-eclaims-claim") {
		t.Fatalf("profiles failed (code=%d): %s", code, out)
	}

	// audit-package (offline)
	out, code = runCLI("audit-package", "--guide", "erx")
	if code != 0 || !strings.Contains(out, "3380655c230ef6ea183d3717e0cafd49eccdbcf26c3494d7ebb72671d5894f4b") {
		t.Fatalf("audit-package offline failed (code=%d): %s", code, out)
	}

	// to-fhir -> save to temp file -> from-fhir
	out, code = runCLI("to-fhir", "--guide", "core", "--mappings", "./examples/mappings", "--mapping", "patient_mapping", "--input", "./examples/sample_patient.json")
	if code != 0 {
		t.Fatalf("to-fhir failed (code=%d): %s", code, out)
	}
	var tr struct {
		Resource   map[string]any `json:"resource"`
		Validation struct {
			Valid bool `json:"valid"`
		} `json:"validation"`
	}
	if err := json.Unmarshal([]byte(out), &tr); err != nil || !tr.Validation.Valid {
		t.Fatalf("unexpected to-fhir output: err=%v out=%s", err, out)
	}

	fhirFile := filepath.Join(t.TempDir(), "patient.fhir.json")
	resBytes, _ := json.Marshal(tr.Resource)
	_ = os.WriteFile(fhirFile, resBytes, 0o644)

	out, code = runCLI("from-fhir", "--guide", "core", "--mappings", "./examples/mappings", "--mapping", "patient_mapping", "--input", fhirFile)
	if code != 0 || !strings.Contains(out, `"Jane Wanjiku"`) {
		t.Fatalf("from-fhir failed (code=%d): %s", code, out)
	}

	// validate (valid=0, invalid=2)
	_, code = runCLI("validate", "--guide", "core", "--profile", "kenya-core-patient", "--input", "./examples/data/valid_patient_fhir.json")
	if code != 0 {
		t.Fatalf("expected exit 0 for valid patient, got %d", code)
	}
	out, code = runCLI("validate", "--guide", "core", "--profile", "kenya-core-patient", "--input", "./examples/data/invalid_patient_fhir.json")
	if code != 2 || !strings.Contains(out, "INVALID_DATE_FORMAT") {
		t.Fatalf("expected exit 2 with INVALID_DATE_FORMAT, got code=%d out=%s", code, out)
	}

	// structuremap
	out, code = runCLI("structuremap", "--mappings", "./examples/mappings", "--mapping", "patient_mapping")
	if code != 0 || !strings.Contains(out, `"resourceType": "StructureMap"`) {
		t.Fatalf("structuremap failed (code=%d): %s", code, out)
	}

	// unknown command -> exit 1
	_, code = runCLI("unknown-cmd")
	if code != 1 {
		t.Fatalf("expected exit 1 on unknown subcommand, got %d", code)
	}

	// routes
	out, code = runCLI("routes", "--pack", "all")
	if code != 0 || !strings.Contains(out, "core.patient.to_fhir") || !strings.Contains(out, "nccp.oncology_claim.to_fhir") {
		t.Fatalf("routes failed (code=%d): %s", code, out)
	}

	// verify against CSV suite (exit 0)
	out, code = runCLI("verify", "--suite", "./examples/verify/hospital_suite.yaml", "--mappings", "./examples/mappings")
	if code != 0 || !strings.Contains(out, "[PASS]") {
		t.Fatalf("verify suite failed (code=%d): %s", code, out)
	}

	// verify against real SQLite DB (valid row -> exit 0; bad row -> exit 2 with diagnostics)
	dbPath := filepath.Join(t.TempDir(), "cli_verify.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
		CREATE TABLE patients (patient_id TEXT, full_name TEXT, birth_date TEXT, gender TEXT);
		INSERT INTO patients VALUES ('P10023', 'Jane Wanjiku', '1995-06-10', 'female');
	`)
	_ = db.Close()
	if err != nil {
		t.Fatal(err)
	}

	out, code = runCLI("verify", "--route", "core.patient.to_fhir", "--db-dialect", "sqlite", "--db-dsn", dbPath, "--table", "patients", "--round-trip")
	if code != 0 || !strings.Contains(out, "1/1 passed") {
		t.Fatalf("verify sqlite pass failed (code=%d): %s", code, out)
	}

	db, _ = sql.Open("sqlite", dbPath)
	_, _ = db.Exec(`INSERT INTO patients VALUES ('P_BAD', 'OneName', '2026-02-30', 'X')`)
	_ = db.Close()

	out, code = runCLI("verify", "--route", "core.patient.to_fhir", "--db-dialect", "sqlite", "--db-dsn", dbPath, "--table", "patients")
	if code != 2 || !strings.Contains(out, "[FAIL]") || !strings.Contains(out, "P_BAD") {
		t.Fatalf("expected exit 2 with P_BAD diagnostics, got code=%d out=%s", code, out)
	}
}
