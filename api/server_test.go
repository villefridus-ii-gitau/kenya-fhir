package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/villefridus-ii-gitau/kenya-fhir/engine"
	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
	"github.com/villefridus-ii-gitau/kenya-fhir/validation"
)

func TestValidationUsesConfiguredGuide(t *testing.T) {
	adapter, err := engine.NewAdapter(engine.Config{Guide: profiles.GuideERx})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		guide string
		want  profiles.GuideID
	}{
		{"", profiles.GuideERx},
		{",\"guide\":\"core\"", profiles.GuideCore},
	} {
		body := `{"resource":{"resourceType":"MedicationRequest"},"profile":"unknown"` + test.guide + `}`
		w := httptest.NewRecorder()
		NewServer(adapter).ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/validate", strings.NewReader(body)))
		var report validation.ValidationResult
		if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil || w.Code != http.StatusOK || report.Guide != test.want {
			t.Fatalf("want guide %q, got HTTP %d %s (decode error: %v)", test.want, w.Code, w.Body, err)
		}
	}
}

func TestImportPredefinedRoutesIsAtomic(t *testing.T) {
	srv := NewServer(nil)
	if err := srv.ImportPredefinedRoutes("core", "unknown"); err == nil || len(srv.ImportedRoutes()) != 0 {
		t.Fatalf("failed import partially changed routes: %v", err)
	}
	if err := srv.ImportPredefinedRoutes("core"); err != nil {
		t.Fatal(err)
	}
	installed := len(srv.ImportedRoutes())
	if err := srv.ImportPredefinedRoutes("erx", "core"); err == nil || len(srv.ImportedRoutes()) != installed {
		t.Fatalf("conflicting import partially changed routes: %v", err)
	}
}

func TestHTTPServerEndpoints(t *testing.T) {
	adapter, err := engine.NewAdapter(engine.Config{Guide: profiles.GuideCore, Version: "1.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = adapter.RegisterMapping([]byte(`
name: patient_mapping
guide: core
resource: Patient
profile: kenya-core-patient
id_field: patient_id
fields:
  patient_id:
    target: id
  sha_number:
    target: identifier[shaNumber].value
  full_name:
    targets:
      - target: name[0].text
      - target: name[0].given
        transform: split_name_given
      - target: name[0].family
        transform: split_name_family
  birth_date:
    target: birthDate
    transform: date
  gender:
    target: gender
`))
	if err != nil {
		t.Fatal(err)
	}

	srv, err := Mount(http.NewServeMux(), adapter, MountOptions{AllowConfigurationWrites: true, EnableUI: true})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Health & Guides & Profiles
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for /health, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/guides", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for /v1/guides, got %d", rec.Code)
	}
	var guidesResp map[string][]any
	_ = json.Unmarshal(rec.Body.Bytes(), &guidesResp)
	if len(guidesResp["guides"]) != 6 {
		t.Fatalf("expected 6 guides, got %d", len(guidesResp["guides"]))
	}

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/profiles?guide=eclaims", nil))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("ke-eclaims-claim")) {
		t.Fatalf("unexpected /v1/profiles response: %d %s", rec.Code, rec.Body.String())
	}

	// 2. Register & list mappings
	postSpec := `{"spec":"name: encounter_mapping\nguide: core\nresource: Encounter\nprofile: kenya-core-encounter\nfields:\n  id:\n    target: id\n"}`
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/mappings", bytes.NewBufferString(postSpec)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for POST /v1/mappings, got %d: %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/mappings", nil))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("encounter_mapping")) {
		t.Fatalf("unexpected GET /v1/mappings: %d %s", rec.Code, rec.Body.String())
	}

	// 3. Transform to FHIR & back from FHIR
	body := `{"mapping":"patient_mapping","record":{"patient_id":"P10023","sha_number":"SHA-900123","full_name":"Jane Wanjiku","birth_date":"1995-06-10","gender":"female"}}`
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/transform/to-fhir", bytes.NewBufferString(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for to-fhir, got %d: %s", rec.Code, rec.Body.String())
	}
	var trResp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &trResp)
	val := trResp["validation"].(map[string]any)
	if val["valid"] != true {
		t.Fatalf("expected valid FHIR resource, got %+v", trResp)
	}

	fromBody, _ := json.Marshal(map[string]any{"mapping": "patient_mapping", "resource": trResp["resource"]})
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/transform/from-fhir", bytes.NewBuffer(fromBody)))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("Jane Wanjiku")) {
		t.Fatalf("expected 200 for from-fhir, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Validate resource + Bundle + ComposeBundle + StructureMap
	valBody, _ := json.Marshal(map[string]any{"guide": "core", "profile": "kenya-core-patient", "resource": trResp["resource"]})
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/validate", bytes.NewBuffer(valBody)))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"valid":true`)) {
		t.Fatalf("unexpected /v1/validate response: %d %s", rec.Code, rec.Body.String())
	}

	bundleReq := `{"type":"transaction","use_uuids":true,"resolve_refs":true,"items":[{"MappingName":"patient_mapping","Record":{"patient_id":"P10023","sha_number":"SHA-900123","full_name":"Jane Wanjiku","birth_date":"1995-06-10","gender":"female"}}]}`
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/bundle", bytes.NewBufferString(bundleReq)))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"resourceType":"Bundle"`)) {
		t.Fatalf("unexpected /v1/bundle response: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/structuremap?mapping=patient_mapping", nil))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"resourceType":"StructureMap"`)) {
		t.Fatalf("unexpected /v1/structuremap response: %d %s", rec.Code, rec.Body.String())
	}

	// 5. Error status codes (405, 400, 404, 422)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/transform/to-fhir", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/structuremap", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/structuremap?mapping=missing", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/transform/to-fhir", bytes.NewBufferString(`{"mapping":"missing","record":{}}`)))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d", rec.Code)
	}

	// 6. UI check
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ui/", nil))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("Kenya FHIR Integration SDK")) {
		t.Fatalf("expected UI page, got %d", rec.Code)
	}
}

func TestMountPredefinedRoutesSmart404AndVerifyAPI(t *testing.T) {
	adapter, err := engine.NewAdapter(engine.Config{
		Guide:       profiles.GuideCore,
		Version:     "1.0.0",
		MappingsDir: "../examples/mappings",
	})
	if err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	srv, err := Mount(mux, adapter, MountOptions{
		Prefix:           "/api/fhir",
		PredefinedGuides: []string{"all"},
	})
	if err != nil {
		t.Fatalf("Mount failed: %v", err)
	}
	if len(srv.ImportedRoutes()) != 13 {
		t.Fatalf("expected 13 predefined routes imported, got %d", len(srv.ImportedRoutes()))
	}

	// 1. GET /api/fhir/v1/routes lists built-in + imported routes
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/fhir/v1/routes", nil))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("core.patient.to_fhir")) {
		t.Fatalf("unexpected /v1/routes response: %d %s", rec.Code, rec.Body.String())
	}

	// 2. Call predefined route directly with plain record JSON
	patientJSON := `{"patient_id":"P10023","sha_number":"SHA-900123","full_name":"Jane Wanjiku","birth_date":"1995-06-10","gender":"female"}`
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/fhir/v1/core/patients", bytes.NewBufferString(patientJSON)))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"valid":true`)) {
		t.Fatalf("predefined route POST /v1/core/patients failed: %d %s", rec.Code, rec.Body.String())
	}

	// 3. Wrong HTTP method on predefined route returns 405 with allowed_methods
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/fhir/v1/core/patients", nil))
	if rec.Code != http.StatusMethodNotAllowed || !bytes.Contains(rec.Body.Bytes(), []byte(`"allowed_methods":["POST"]`)) {
		t.Fatalf("expected 405 with allowed_methods, got %d %s", rec.Code, rec.Body.String())
	}

	// 4. Typo on route returns 404 with closest route suggestion
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/fhir/v1/core/patints", bytes.NewBufferString("{}")))
	if rec.Code != http.StatusNotFound || !bytes.Contains(rec.Body.Bytes(), []byte(`"suggestion":"/v1/core/patients"`)) {
		t.Fatalf("expected 404 with suggestion /v1/core/patients, got %d %s", rec.Code, rec.Body.String())
	}

	// 5. POST /v1/verify/run executes inline verification suite
	suiteBody := `{
		"name": "api-verify",
		"cases": [{
			"name": "valid patient",
			"route_id": "core.patient.to_fhir",
			"records": [{"patient_id":"P10023","sha_number":"SHA-900123","full_name":"Jane Wanjiku","birth_date":"1995-06-10","gender":"female"}],
			"expect": {"status_code": 200, "fhir_valid": true, "resource_type": "Patient"}
		}]
	}`
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/fhir/v1/verify/run", bytes.NewBufferString(suiteBody)))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"passed":true`)) {
		t.Fatalf("POST /v1/verify/run failed: %d %s", rec.Code, rec.Body.String())
	}

	// 6. Reject external database DSN over HTTP for security
	dsnBody := `{"name":"bad","database":{"dialect":"sqlite","dsn":"/etc/passwd"},"cases":[{"name":"c","route_id":"core.patient.to_fhir"}]}`
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/fhir/v1/verify/run", bytes.NewBufferString(dsnBody)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 rejecting external DSN over HTTP, got %d", rec.Code)
	}
}

func TestServerInputAndConfigurationBoundaries(t *testing.T) {
	adapter, err := engine.NewAdapter(engine.Config{})
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(adapter)
	for _, tc := range []struct {
		path, body string
		code       int
	}{
		{"/v1/validate", "{} {}", 400},
		{"/v1/validate", strings.Repeat(" ", maxRequestBytes+1), 413},
		{"/v1/routes/import", `{"pack":"core"}`, 403},
		{"/v1/mappings", `{"spec":"example"}`, 403},
		{"/v1/verify/run", `{"cases":[{"path":"/health","records":[{}]}]}`, 400},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body))
		r.ContentLength = -1
		srv.ServeHTTP(w, r)
		if w.Code != tc.code || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d", tc.path, w.Code)
		}
	}
}

func TestMountConflictReturnsError(t *testing.T) {
	adapter, err := engine.NewAdapter(engine.Config{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	if _, err := Mount(mux, adapter, MountOptions{Prefix: "/fhir"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Mount(mux, adapter, MountOptions{Prefix: "/fhir"}); err == nil {
		t.Fatal("expected a mount conflict")
	}
}

func TestHTTPBundleBodyBoundaries(t *testing.T) {
	adapter, err := engine.NewAdapter(engine.Config{})
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(adapter)
	for body, want := range map[string]int{
		`null`:                           http.StatusBadRequest,
		`{} {}`:                          http.StatusBadRequest,
		`{"items":[{"Mapping":"YQ=="}]}`: http.StatusForbidden,
	} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/bundle", strings.NewReader(body)))
		if rec.Code != want {
			t.Errorf("body %s: got %d, want %d (%s)", body, rec.Code, want, rec.Body)
		}
	}
}
