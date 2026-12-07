package tests

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/villefridus-ii-gitau/kenya-fhir/api"
	"github.com/villefridus-ii-gitau/kenya-fhir/engine"
	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
)

func newHTTPServer(t *testing.T) *api.Server {
	t.Helper()
	a, err := engine.NewAdapter(engine.Config{
		Guide:       profiles.GuideCore,
		MappingsDir: "../examples/mappings",
	})
	if err != nil {
		t.Fatal(err)
	}
	return api.NewServer(a)
}

func postJSON(s *api.Server, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
	return rec
}

// Misspelled JSON fields in control-plane requests must be 400s naming the
// bad field with a suggestion — never silently treated as omitted (which
// would validate against the wrong guide or transform with the wrong
// mapping).
func TestHTTPMisspelledBodyFieldsRejected(t *testing.T) {
	srv := newHTTPServer(t)

	rec := postJSON(srv, "/v1/validate", `{"guid":"erx","resource":{"resourceType":"Patient"}}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "did you mean") || !strings.Contains(rec.Body.String(), "guide") {
		t.Fatalf("validate guid typo: code=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = postJSON(srv, "/v1/transform/to-fhir", `{"mappign":"patient_mapping","record":{"patient_id":"P1"}}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "mapping") {
		t.Fatalf("to-fhir mappign typo: code=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = postJSON(srv, "/v1/validate", `{"guide":"core","guide":"erx","resource":{"resourceType":"Patient"}}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "duplicate") {
		t.Fatalf("validate duplicate guide: code=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPMisspelledQueryParamsRejected(t *testing.T) {
	srv := newHTTPServer(t)

	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/profiles?guid=core", nil))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "did you mean") {
		t.Fatalf("profiles ?guid=: code=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/structuremap?mappign=patient_mapping", nil))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "mapping") {
		t.Fatalf("structuremap ?mappign=: code=%d body=%s", rec.Code, rec.Body.String())
	}
}

// Bundle items accept both Go field names and snake_case, but reject other
// misspellings instead of decoding to an empty item.
func TestHTTPBundleItemSpellings(t *testing.T) {
	srv := newHTTPServer(t)

	rec := postJSON(srv, "/v1/bundle", `{"type":"transaction","items":[{"mapping_name":"patient_mapping","record":{"patient_id":"P10023","full_name":"Jane Wanjiku"}}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("snake_case bundle item: code=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = postJSON(srv, "/v1/bundle", `{"type":"transaction","items":[{"MappingName":"patient_mapping","Record":{"patient_id":"P10023","full_name":"Jane Wanjiku"}}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("Go-name bundle item: code=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = postJSON(srv, "/v1/bundle", `{"type":"transaction","items":[{"resorce":{"resourceType":"Patient"}}]}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "did you mean") {
		t.Fatalf("misspelled bundle item key: code=%d body=%s", rec.Code, rec.Body.String())
	}
}
