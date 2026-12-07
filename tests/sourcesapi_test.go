package tests

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/villefridus-ii-gitau/kenya-fhir/api"
	"github.com/villefridus-ii-gitau/kenya-fhir/engine"
	"github.com/villefridus-ii-gitau/kenya-fhir/exchange"
	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
	"github.com/villefridus-ii-gitau/kenya-fhir/routes"
	"github.com/villefridus-ii-gitau/kenya-fhir/sources"
	"github.com/villefridus-ii-gitau/kenya-fhir/sources/generic"
	"github.com/villefridus-ii-gitau/kenya-fhir/sources/nosql"
	sqlsource "github.com/villefridus-ii-gitau/kenya-fhir/sources/sql"
	"github.com/villefridus-ii-gitau/kenya-fhir/verify"
)

// --- sources ---

type pagingExecutor struct {
	rows        []map[string]any
	ignoreLimit bool
	maxPage     int // if > 0, never return more than this many rows per call
}

func (e *pagingExecutor) PingContext(context.Context) error { return nil }
func (e *pagingExecutor) Close() error                      { return nil }
func (e *pagingExecutor) QueryRows(_ context.Context, query string, _ ...any) ([]map[string]any, error) {
	offset, limit := 0, 0
	if m := regexp.MustCompile(`OFFSET (\d+)`).FindStringSubmatch(query); m != nil {
		offset, _ = strconv.Atoi(m[1])
	}
	if m := regexp.MustCompile(`LIMIT (\d+)`).FindStringSubmatch(query); m != nil {
		limit, _ = strconv.Atoi(m[1])
	}
	if e.ignoreLimit {
		limit = len(e.rows)
	}
	if e.maxPage > 0 && (limit <= 0 || limit > e.maxPage) {
		limit = e.maxPage
	}
	if offset >= len(e.rows) {
		return nil, nil
	}
	end := len(e.rows)
	if limit > 0 && offset+limit < end {
		end = offset + limit
	}
	return e.rows[offset:end], nil
}

func drainStream(t *testing.T, out <-chan map[string]any, errs <-chan error) []map[string]any {
	t.Helper()
	var rows []map[string]any
	for out != nil || errs != nil {
		select {
		case r, ok := <-out:
			if !ok {
				out = nil
				continue
			}
			rows = append(rows, r)
		case e, ok := <-errs:
			if !ok {
				errs = nil
				continue
			}
			t.Fatalf("stream error: %v", e)
		}
	}
	return rows
}

func TestSQLStreamHonoursLimitCap(t *testing.T) {
	rows := []map[string]any{{"id": 1}, {"id": 2}, {"id": 3}, {"id": 4}, {"id": 5}}
	for _, ignore := range []bool{false, true} {
		c := sqlsource.NewConnector(sqlsource.DialectSQLite, "", &pagingExecutor{rows: rows, ignoreLimit: ignore})
		out, errs := c.StreamRecords(context.Background(), "t", sources.QueryOptions{Limit: 2})
		got := drainStream(t, out, errs)
		if len(got) != 2 {
			t.Fatalf("ignoreLimit=%v: streamed %d rows, want the Limit cap of 2", ignore, len(got))
		}
	}
	// Short pages from the executor still page correctly when unlimited.
	c := sqlsource.NewConnector(sqlsource.DialectSQLite, "", &pagingExecutor{rows: rows, maxPage: 2})
	out, errs := c.StreamRecords(context.Background(), "t", sources.QueryOptions{})
	if got := drainStream(t, out, errs); len(got) != 5 {
		t.Fatalf("short-page unlimited stream: got %d rows, want 5", len(got))
	}
}

func TestGenericOrderingNilFilterAndWatermark(t *testing.T) {
	ctx := context.Background()
	c := generic.NewConnector()
	c.AddRecords("patients",
		map[string]any{"id": 2, "updated_at": "2026-01-02T00:00:00Z"},
		map[string]any{"id": 1, "updated_at": "2026-01-03T00:00:00Z"},
		map[string]any{"name": "no-id"},
	)
	got, err := c.FetchRecords(ctx, "patients", sources.QueryOptions{OrderBy: "id"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || fmt.Sprint(got[0]["id"]) != "1" || fmt.Sprint(got[1]["id"]) != "2" {
		t.Fatalf("OrderBy ignored: %v", got)
	}
	got, _ = c.FetchRecords(ctx, "patients", sources.QueryOptions{OrderBy: "id DESC"})
	// Descending: the undated/nil-id row sorts first (nils are greatest,
	// matching SQL DESC), then ids 2, 1.
	if len(got) != 3 || fmt.Sprint(got[1]["id"]) != "2" || fmt.Sprint(got[2]["id"]) != "1" {
		t.Fatalf("OrderBy DESC ignored: %v", got)
	}
	got, _ = c.FetchRecords(ctx, "patients", sources.QueryOptions{Filters: map[string]any{"id": nil}})
	if len(got) != 1 || got[0]["name"] != "no-id" {
		t.Fatalf("nil filter should match absent fields (IS NULL): %v", got)
	}

	events, err := c.TrackChanges(ctx, "patients", "2026-01-02T12:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("watermark: got %d events, want only the newer dated record (undated excluded)", len(events))
	}
	if _, err := c.TrackChanges(ctx, "patints", ""); err == nil {
		t.Error("TrackChanges on typo'd collection: expected error")
	}
	if err := c.LoadJSON("c", []byte("null")); err == nil {
		t.Error("LoadJSON null: expected error")
	}
	if err := c.LoadCSV("c", strings.NewReader("id,id\n1,2\n")); err == nil {
		t.Error("LoadCSV duplicate header: expected error")
	}

	mem := nosql.NewMemoryDocumentStore()
	if _, err := mem.Changes(ctx, "nope", ""); err == nil {
		t.Error("nosql Changes on unknown collection: expected error")
	}
}

func TestSQLOrderByDirectionAndNullFilter(t *testing.T) {
	exec := &capturingExecutor{}
	c := sqlsource.NewConnector(sqlsource.Dialect("sqlite"), "", exec)
	if _, err := c.FetchRecords(context.Background(), "patients", sources.QueryOptions{OrderBy: "id DESC", Filters: map[string]any{"id": nil}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(exec.query, `"id" DESC`) {
		t.Errorf("DESC ordering lost: %s", exec.query)
	}
	if !strings.Contains(exec.query, `"id" IS NULL`) {
		t.Errorf("nil filter should be IS NULL: %s", exec.query)
	}
}

// --- HTTP ---

func newWriteServer(t *testing.T) *api.Server {
	t.Helper()
	a, err := engine.NewAdapter(engine.Config{Guide: profiles.GuideCore, MappingsDir: "../examples/mappings"})
	if err != nil {
		t.Fatal(err)
	}
	srv, err := api.Mount(http.NewServeMux(), a, api.MountOptions{AllowConfigurationWrites: true, PredefinedGuides: []string{"core"}})
	if err != nil {
		t.Fatal(err)
	}
	return srv
}

func TestHTTPRequiredFieldsAndMediaType(t *testing.T) {
	srv := newWriteServer(t)

	cases := []struct{ path, body, want string }{
		{"/v1/transform/to-fhir", `{"mapping":"patient_mapping"}`, "record is required"},
		{"/v1/transform/to-fhir", `{"record":{"patient_id":"P1"}}`, "mapping is required"},
		{"/v1/transform/from-fhir", `{"mapping":"patient_mapping"}`, "resource is required"},
		{"/v1/validate", `{"guide":"core"}`, "resource is required"},
		{"/v1/bundle", `{}`, "items is required"},
		{"/v1/routes/import", `{"pack":"core","guides":["nccp"]}`, "only one of"},
	}
	for _, tc := range cases {
		rec := postJSON(srv, tc.path, tc.body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("%s %s: code=%d body=%s, want 400 containing %q", tc.path, tc.body, rec.Code, rec.Body.String(), tc.want)
		}
	}

	// Wrong media type is 415; type errors name the field.
	req := httptest.NewRequest(http.MethodPost, "/v1/validate", strings.NewReader(`{"resource":{"resourceType":"Patient"}}`))
	req.Header.Set("Content-Type", "text/plain")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain body: code=%d body=%s, want 415", rec.Code, rec.Body.String())
	}

	rec = postJSON(srv, "/v1/validate", `{"guide":123,"resource":{"resourceType":"Patient"}}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "cannot unmarshal") {
		t.Errorf("guide type error: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// 405s carry Allow; HEAD works on GET endpoints.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/transform/to-fhir", nil))
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "POST" {
		t.Errorf("GET to-fhir: code=%d Allow=%q", rec.Code, rec.Header().Get("Allow"))
	}
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, "/v1/routes", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("HEAD /v1/routes: code=%d", rec.Code)
	}
}

func TestHTTPAmbiguousWrappedBody(t *testing.T) {
	srv := newWriteServer(t)
	rec := postJSON(srv, "/v1/core/patients", `{"record":{"patient_id":"INNER"},"patient_id":"OUTER"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "ambiguous") {
		t.Fatalf("ambiguous wrapped body silently dropped OUTER: code=%d body=%s", rec.Code, rec.Body.String())
	}
}

// --- exchange / verify / routes ---

func TestExchangeConfigValidation(t *testing.T) {
	err := exchange.ValidateConfig(exchange.Config{
		BaseURL: "https://hie.example.go.ke", Stage: exchange.StageProduction,
		CertificationAttested: true, CertificationID: "TODO",
	})
	if err == nil || !strings.Contains(err.Error(), "placeholder") {
		t.Fatalf("placeholder cert ID: got %v", err)
	}
	err = exchange.ValidateConfig(exchange.Config{BaseURL: "htps://hie.example.go.ke"})
	if err == nil || !strings.Contains(err.Error(), "did you mean") {
		t.Fatalf("scheme typo: got %v", err)
	}
	err = exchange.ValidateConfig(exchange.Config{
		BaseURL: "https://hie.example.go.ke", Stage: exchange.EnvironmentStage("Production"),
		CertificationAttested: true, CertificationID: "DHA-CERT-2026-12345",
	})
	if err != nil {
		t.Fatalf("valid production config: %v", err)
	}
}

func TestValidatePackNormalisation(t *testing.T) {
	reg := profiles.NewRegistry()
	pack := &routes.RoutePack{Name: "p", Routes: []routes.RouteSpec{{
		ID: " x.route ", Method: "post", Path: "/x", Mode: "TO-FHIR", Guide: "core",
	}}}
	if err := routes.ValidatePack(pack, reg); err == nil {
		t.Fatal("TO-FHIR without mapping bypassed the mapping-required check")
	}
	pack.Routes[0].Mapping = "patient_mapping"
	pack.Routes[0].Mode = "validate"
	if err := routes.ValidatePack(pack, reg); err != nil {
		t.Fatal(err)
	}
	if pack.Routes[0].ID != "x.route" || pack.Routes[0].Method != "POST" {
		t.Fatalf("normalization not applied in place: %+v", pack.Routes[0])
	}

	badProfile := &routes.RoutePack{Name: "p2", Routes: []routes.RouteSpec{{
		ID: "y", Method: "POST", Path: "/y", Mode: "validate", Profile: "garbage-profile-typo",
	}}}
	if err := routes.ValidatePack(badProfile, reg); err == nil {
		t.Fatal("profile without guide typo: expected error")
	}

	badResource := &routes.RoutePack{Name: "p3", Routes: []routes.RouteSpec{{
		ID: "z", Method: "POST", Path: "/z", Mode: "validate", Guide: "core", ExpectedResource: "Patent",
	}}}
	if err := routes.ValidatePack(badResource, reg); err == nil || !strings.Contains(err.Error(), "did you mean") {
		t.Fatalf("bad expected_resource: got %v", err)
	}
}

func TestVerifyRouteConflictAndLinkLocal(t *testing.T) {
	runner := verify.NewRunner(verify.Options{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		}),
	})
	report, err := runner.RunSuite(context.Background(), &verify.VerifySuite{
		Name: "s",
		Cases: []verify.TestCase{{
			Name:    "conflict",
			RouteID: "core.patient.to_fhir",
			Path:    "/health",
			Method:  "DELETE",
			Records: []map[string]any{{"patient_id": "P1"}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Passed || len(report.Cases) != 1 || !strings.Contains(report.Cases[0].Error, "both route_id") {
		t.Fatalf("route+path override should fail closed: %+v", report.Cases)
	}

	remote := verify.NewRunner(verify.Options{BaseURL: "https://169.254.169.254/latest"})
	if _, err := remote.RunSuite(context.Background(), &verify.VerifySuite{
		Name:  "s",
		Cases: []verify.TestCase{{Name: "c", Path: "/v1/guides"}},
	}); err == nil || !strings.Contains(err.Error(), "link-local") {
		t.Fatalf("link-local base URL: got %v", err)
	}
}
