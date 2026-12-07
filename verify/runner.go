package verify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/villefridus-ii-gitau/kenya-fhir/engine"
	"github.com/villefridus-ii-gitau/kenya-fhir/internal/jsonutil"
	"github.com/villefridus-ii-gitau/kenya-fhir/internal/suggest"
	"github.com/villefridus-ii-gitau/kenya-fhir/routes"
	"github.com/villefridus-ii-gitau/kenya-fhir/sources"
	"github.com/villefridus-ii-gitau/kenya-fhir/sources/generic"
	sqlconn "github.com/villefridus-ii-gitau/kenya-fhir/sources/sql"
	"github.com/villefridus-ii-gitau/kenya-fhir/terminology"
	"github.com/villefridus-ii-gitau/kenya-fhir/validation"
)

// Options configures a Runner. Provide either BaseURL (for an already running server)
// or Handler (for ephemeral in-process HTTP testing).
type Options struct {
	BaseURL     string
	BearerToken string
	Handler     http.Handler
	Adapter     *engine.FHIRAdapter
	Connector   sources.Connector
	Routes      []routes.RouteSpec
	HTTPClient  *http.Client
}

// QuickOptions configures single-command verification via Runner.RunQuick.
type QuickOptions struct {
	RouteID   string
	Table     string
	Limit     int
	RoundTrip bool
}

// Runner executes VerifySuites against live or in-process Kenya FHIR HTTP routes
// using database records, CSV/JSON files, or inline payloads.
type Runner struct {
	opts Options
}

// NewRunner creates a Runner with the given Options.
func NewRunner(opts Options) *Runner {
	client := &http.Client{Timeout: 15 * time.Second}
	if opts.HTTPClient != nil {
		client.Transport = opts.HTTPClient.Transport
		client.Jar = opts.HTTPClient.Jar
		if opts.HTTPClient.Timeout > 0 {
			client.Timeout = opts.HTTPClient.Timeout
		}
	}
	if opts.HTTPClient != nil && opts.HTTPClient.CheckRedirect != nil {
		client.CheckRedirect = opts.HTTPClient.CheckRedirect
	} else {
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	opts.HTTPClient = client
	return &Runner{opts: opts}
}

// RunQuick runs a quick verification check against a single predefined route ID
// using either the configured Connector or the route's default SourceTable.
func (r *Runner) RunQuick(ctx context.Context, q QuickOptions) (*VerificationReport, error) {
	if q.RouteID == "" {
		return nil, fmt.Errorf("quick verification requires a route ID")
	}
	valid := true
	suite := &VerifySuite{
		Name: "quick:" + q.RouteID,
		Cases: []TestCase{
			{
				Name:    q.RouteID,
				RouteID: q.RouteID,
				Table:   q.Table,
				Limit:   q.Limit,
				Expect: Expectation{
					StatusCode: http.StatusOK,
					FHIRValid:  &valid,
					RoundTrip:  q.RoundTrip,
				},
			},
		},
	}
	return r.RunSuite(ctx, suite)
}

// RunSuite executes every TestCase in suite and returns a full VerificationReport.
func (r *Runner) RunSuite(ctx context.Context, suite *VerifySuite) (*VerificationReport, error) {
	if r == nil {
		return nil, fmt.Errorf("verify runner is not initialized; use NewRunner")
	}
	if suite == nil {
		return nil, fmt.Errorf("verify suite is nil")
	}
	if len(suite.Cases) == 0 {
		return nil, fmt.Errorf("verify suite %q must define at least one test case", suite.Name)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	baseURL := "http://localhost" // Handler requests are dispatched in process.
	if r.opts.BaseURL == "" {
		if r.opts.Handler == nil {
			return nil, fmt.Errorf("verify Runner requires BaseURL or Handler")
		}
	} else {
		base, err := url.Parse(r.opts.BaseURL)
		if err != nil || base.Hostname() == "" || base.User != nil || base.RawQuery != "" || base.ForceQuery || strings.Contains(r.opts.BaseURL, "#") {
			return nil, fmt.Errorf("invalid verification base URL")
		}
		ip, _ := netip.ParseAddr(base.Hostname())
		if ip.IsLinkLocalUnicast() {
			return nil, fmt.Errorf("verification base URL must not use a link-local address")
		}
		local := ip.IsLoopback() || strings.EqualFold(base.Hostname(), "localhost")
		if base.Scheme != "http" && base.Scheme != "https" {
			return nil, fmt.Errorf("invalid verification base URL scheme %q%s; use https", base.Scheme, suggest.Hint(base.Scheme, []string{"https", "http"}))
		}
		if base.Scheme != "https" && !(base.Scheme == "http" && local) {
			return nil, fmt.Errorf("remote verification requires HTTPS outside loopback")
		}
		baseURL = strings.TrimRight(r.opts.BaseURL, "/")
	}

	conn := r.opts.Connector
	if sources.IsNilConnector(conn) {
		conn = nil
	}
	var ownConn sources.Connector
	if conn == nil && suite.Database != nil {
		var err error
		ownConn, err = openConnectorFromConfig(ctx, suite.Database)
		if err != nil {
			return nil, err
		}
		defer ownConn.Close()
		conn = ownConn
	}

	routeMap := r.buildRouteMap()
	var discoveredSchemas []sources.TableSchema
	if conn != nil {
		discoveredSchemas, _ = conn.DiscoverSchema(ctx)
	}

	report := &VerificationReport{
		SuiteName:  suite.Name,
		Passed:     true,
		TotalCases: len(suite.Cases),
		Cases:      make([]CaseResult, 0, len(suite.Cases)),
	}

	for _, tc := range suite.Cases {
		cr := r.runCase(ctx, baseURL, conn, discoveredSchemas, routeMap, tc)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		report.TotalRecords += cr.TotalRecords
		report.PassedRecords += cr.PassedRecords
		report.FailedRecords += cr.FailedRecords
		if cr.Error != "" || cr.FailedRecords > 0 {
			report.Passed = false
		}
		report.Cases = append(report.Cases, cr)
	}

	return report, nil
}

func (r *Runner) buildRouteMap() map[string]routes.RouteSpec {
	m := make(map[string]routes.RouteSpec)
	if len(r.opts.Routes) > 0 {
		for _, rt := range r.opts.Routes {
			m[rt.ID] = rt
		}
		return m
	}
	if pack, err := routes.PredefinedPack("all"); err == nil {
		for _, rt := range pack.Routes {
			m[rt.ID] = rt
		}
	}
	return m
}

func (r *Runner) runCase(
	ctx context.Context,
	baseURL string,
	conn sources.Connector,
	schemas []sources.TableSchema,
	routeMap map[string]routes.RouteSpec,
	tc TestCase,
) CaseResult {
	cr := CaseResult{
		Name:    tc.Name,
		RouteID: tc.RouteID,
		Table:   tc.Table,
	}

	method := strings.ToUpper(strings.TrimSpace(tc.Method))
	path := strings.TrimSpace(tc.Path)
	var matchedRoute routes.RouteSpec
	hasRoute := false

	if tc.RouteID != "" {
		rt, ok := routeMap[tc.RouteID]
		if !ok {
			available := make([]string, 0, len(routeMap))
			for id := range routeMap {
				available = append(available, id)
			}
			sort.Strings(available)
			cr.Error = fmt.Sprintf("unknown route_id %q (available: %s)%s",
				tc.RouteID, strings.Join(available, ", "), suggest.Hint(tc.RouteID, available))
			return cr
		}
		matchedRoute = rt
		hasRoute = true
		if strings.TrimSpace(tc.Path) != "" || strings.TrimSpace(tc.Method) != "" {
			conflicts := []string{}
			if strings.TrimSpace(tc.Path) != "" {
				conflicts = append(conflicts, "path")
			}
			if strings.TrimSpace(tc.Method) != "" {
				conflicts = append(conflicts, "method")
			}
			cr.Error = fmt.Sprintf("case %q specifies both route_id %q and explicit %s; use route_id alone or path/method alone", tc.Name, tc.RouteID, strings.Join(conflicts, " and "))
			return cr
		}
		if method == "" {
			method = rt.Method
		}
		if path == "" {
			path = rt.Path
		}
		if cr.Table == "" {
			cr.Table = rt.SourceTable
		}
	}

	if method == "" {
		method = http.MethodPost
	}
	if path == "" {
		cr.Error = fmt.Sprintf("case %q must specify route_id or path", tc.Name)
		return cr
	}

	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		cr.Error = "verification path must start with a single slash"
		return cr
	}
	if strings.Contains(path, "\\") {
		cr.Error = "invalid verification path"
		return cr
	}
	for _, seg := range strings.Split(path, "/") {
		if seg == "." || seg == ".." {
			cr.Error = "invalid verification path: dot segments are not allowed"
			return cr
		}
	}
	if _, err := url.ParseRequestURI(path); err != nil {
		cr.Error = fmt.Sprintf("invalid verification path %q: %v", path, err)
		return cr
	}
	// Load input records (inline or from Mode B connector)
	records := tc.Records
	if len(records) == 0 {
		if conn == nil {
			cr.Error = fmt.Sprintf("case %q has no inline records and no database/file connector configured", tc.Name)
			return cr
		}
		if cr.Table == "" {
			cr.Error = fmt.Sprintf("case %q requires a table name to fetch database records", tc.Name)
			return cr
		}
		if warn := r.checkTableSchema(tc.Name, cr.Table, matchedRoute.Mapping, schemas); warn != nil {
			cr.SchemaWarnings = append(cr.SchemaWarnings, *warn)
		}
		fetched, err := conn.FetchRecords(ctx, cr.Table, sources.QueryOptions{
			Filters: tc.Filters,
			OrderBy: tc.OrderBy,
			Limit:   tc.Limit,
		})
		if err != nil {
			cr.Error = fmt.Sprintf("fetching records from %q: %v", cr.Table, err)
			return cr
		}
		if len(fetched) == 0 {
			cr.Error = fmt.Sprintf("no records found in table %q matching query", cr.Table)
			return cr
		}
		if tc.Limit > 0 && len(fetched) > tc.Limit {
			fetched = fetched[:tc.Limit]
		}
		records = fetched
	}

	cr.TotalRecords = len(records)
	for idx, rec := range records {
		if ctx.Err() != nil {
			break
		}
		rr := r.executeAndAssert(ctx, baseURL, method, path, idx, rec, matchedRoute, hasRoute, routeMap, tc.Expect)
		if rr.Passed {
			cr.PassedRecords++
		} else {
			cr.FailedRecords++
		}
		cr.Records = append(cr.Records, rr)
	}
	return cr
}

func (r *Runner) checkTableSchema(caseName, table, mappingName string, schemas []sources.TableSchema) *SchemaWarning {
	if r.opts.Adapter == nil || mappingName == "" || len(schemas) == 0 {
		return nil
	}
	spec, ok := r.opts.Adapter.Mapper().GetSpec(mappingName)
	if !ok {
		return nil
	}
	var tblSchema *sources.TableSchema
	for i := range schemas {
		if strings.EqualFold(schemas[i].Name, table) {
			tblSchema = &schemas[i]
			break
		}
	}
	if tblSchema == nil {
		return &SchemaWarning{
			CaseName: caseName,
			Table:    table,
			Mapping:  mappingName,
			Message:  fmt.Sprintf("table %q was not reported by schema discovery", table),
		}
	}
	colSet := make(map[string]bool, len(tblSchema.Columns))
	avail := make([]string, 0, len(tblSchema.Columns))
	for _, c := range tblSchema.Columns {
		colSet[strings.ToLower(c.Name)] = true
		avail = append(avail, c.Name)
	}
	var missing []string
	for fieldName, fm := range spec.Fields {
		topField := strings.Split(fieldName, ".")[0]
		if colSet[strings.ToLower(topField)] {
			continue
		}
		hasDefault := false
		for _, rule := range fm.Rules() {
			if rule.Default != nil {
				hasDefault = true
			}
		}
		if !hasDefault {
			missing = append(missing, topField)
		}
	}
	sort.Strings(missing)
	if len(missing) == 0 {
		return nil
	}
	return &SchemaWarning{
		CaseName:         caseName,
		Table:            table,
		Mapping:          mappingName,
		MissingColumns:   missing,
		AvailableColumns: avail,
		Message: fmt.Sprintf("table %q is missing mapping field column(s) %v (available columns: %v)",
			table, missing, avail),
	}
}

func (r *Runner) executeAndAssert(
	ctx context.Context,
	baseURL, method, path string,
	idx int,
	rec map[string]any,
	route routes.RouteSpec,
	hasRoute bool,
	routeMap map[string]routes.RouteSpec,
	expect Expectation,
) RecordResult {
	targetURL := baseURL + path
	rr := RecordResult{
		Index:    idx,
		RecordID: inferRecordID(rec),
		Method:   method,
		URL:      targetURL,
		Passed:   true,
	}

	status, respMap, rawBody, err := r.doJSONRequest(ctx, method, targetURL, rec)
	if err != nil {
		rr.Passed = false
		rr.Failures = append(rr.Failures, AssertionFailure{
			Check:   "http_request",
			Message: fmt.Sprintf("HTTP request failed: %v", err),
		})
		return rr
	}
	rr.StatusCode = status
	rr.Response = respMap

	// Extract FHIR validation issues for diagnostics
	rr.ValidationIssues = extractValidationIssues(respMap)

	expectedStatus := expect.StatusCode
	if expectedStatus == 0 {
		expectedStatus = http.StatusOK
	}
	if status != expectedStatus {
		rr.Passed = false
		rr.Failures = append(rr.Failures, AssertionFailure{
			Check:    "status_code",
			Expected: expectedStatus,
			Actual:   status,
			Message:  fmt.Sprintf("expected HTTP %d, got %d (%s)", expectedStatus, status, strings.TrimSpace(rawBody)),
		})
	}

	if expect.FHIRValid != nil {
		actualValid, ok := extractFHIRValid(respMap)
		if !ok || actualValid != *expect.FHIRValid {
			rr.Passed = false
			rr.Failures = append(rr.Failures, AssertionFailure{
				Check:    "fhir_valid",
				Path:     "validation.valid",
				Expected: *expect.FHIRValid,
				Actual:   actualValid,
				Message:  fmt.Sprintf("expected FHIR validation valid=%v, got %v", *expect.FHIRValid, actualValid),
			})
		}
	}

	if expect.ResourceType != "" {
		actualRT := extractResourceType(respMap)
		if actualRT != expect.ResourceType {
			rr.Passed = false
			rr.Failures = append(rr.Failures, AssertionFailure{
				Check:    "resource_type",
				Path:     "resource.resourceType",
				Expected: expect.ResourceType,
				Actual:   actualRT,
				Message:  fmt.Sprintf("expected resourceType %q, got %q", expect.ResourceType, actualRT),
			})
		}
	}

	if expect.ProfileURL != "" {
		actualProf := extractProfileURL(respMap)
		if actualProf != expect.ProfileURL {
			rr.Passed = false
			rr.Failures = append(rr.Failures, AssertionFailure{
				Check:    "profile_url",
				Path:     "validation.profile_url",
				Expected: expect.ProfileURL,
				Actual:   actualProf,
				Message:  fmt.Sprintf("expected profile_url %q, got %q", expect.ProfileURL, actualProf),
			})
		}
	}

	for _, reqPath := range expect.RequiredPaths {
		val, found := getJSONPath(respMap, reqPath)
		if !found || val == nil || strings.TrimSpace(fmt.Sprint(val)) == "" {
			rr.Passed = false
			rr.Failures = append(rr.Failures, AssertionFailure{
				Check:   "required_path",
				Path:    reqPath,
				Message: fmt.Sprintf("expected non-empty value at %q, but it was missing or empty", reqPath),
			})
		}
	}

	eqKeys := make([]string, 0, len(expect.Equals))
	for k := range expect.Equals {
		eqKeys = append(eqKeys, k)
	}
	sort.Strings(eqKeys)
	for _, p := range eqKeys {
		expVal := expandTemplate(expect.Equals[p], rec)
		actVal, found := getJSONPath(respMap, p)
		if !found || !valuesEqual(expVal, actVal) {
			rr.Passed = false
			rr.Failures = append(rr.Failures, AssertionFailure{
				Check:    "equals",
				Path:     p,
				Expected: expVal,
				Actual:   actVal,
				Message:  fmt.Sprintf("path %q: expected %v, got %v", p, expVal, actVal),
			})
		}
	}

	conKeys := make([]string, 0, len(expect.Contains))
	for k := range expect.Contains {
		conKeys = append(conKeys, k)
	}
	sort.Strings(conKeys)
	for _, p := range conKeys {
		substr := fmt.Sprint(expandTemplate(expect.Contains[p], rec))
		actVal, found := getJSONPath(respMap, p)
		if !found || !strings.Contains(fmt.Sprint(actVal), substr) {
			rr.Passed = false
			rr.Failures = append(rr.Failures, AssertionFailure{
				Check:    "contains",
				Path:     p,
				Expected: substr,
				Actual:   actVal,
				Message:  fmt.Sprintf("path %q: expected %q to contain %q", p, fmt.Sprint(actVal), substr),
			})
		}
	}

	if len(expect.ExpectedErrorCodes) > 0 {
		present := make(map[string]bool)
		for _, iss := range rr.ValidationIssues {
			present[iss.Code] = true
		}
		for _, code := range expect.ExpectedErrorCodes {
			if !present[code] {
				rr.Passed = false
				rr.Failures = append(rr.Failures, AssertionFailure{
					Check:    "expected_error_code",
					Expected: code,
					Message:  fmt.Sprintf("expected validation issue code %q was not reported", code),
				})
			}
		}
	}

	if expect.RoundTrip && rr.Passed {
		resObj, _ := respMap["resource"].(map[string]any)
		if rtFail := r.verifyRoundTrip(ctx, baseURL, rec, resObj, route, hasRoute, routeMap, expect.ReverseRouteID); rtFail != nil {
			rr.Passed = false
			rr.Failures = append(rr.Failures, *rtFail)
		}
	}

	return rr
}

func (r *Runner) verifyRoundTrip(
	ctx context.Context,
	baseURL string,
	orig map[string]any,
	fhirRes map[string]any,
	route routes.RouteSpec,
	hasRoute bool,
	routeMap map[string]routes.RouteSpec,
	reverseRouteID string,
) *AssertionFailure {
	if resourceType, _ := fhirRes["resourceType"].(string); resourceType == "" {
		return &AssertionFailure{Check: "round_trip", Message: "round trip requires a FHIR resource in the forward response"}
	}
	var status int
	var resp map[string]any
	var raw string
	var err error

	if reverseRouteID != "" {
		revRoute, ok := routeMap[reverseRouteID]
		if !ok {
			available := make([]string, 0, len(routeMap))
			for id := range routeMap {
				available = append(available, id)
			}
			sort.Strings(available)
			return &AssertionFailure{
				Check:   "round_trip",
				Message: fmt.Sprintf("unknown reverse_route_id %q%s", reverseRouteID, suggest.Hint(reverseRouteID, available)),
			}
		}
		status, resp, raw, err = r.doJSONRequest(ctx, revRoute.Method, baseURL+revRoute.Path, fhirRes)
	} else if hasRoute && route.Mapping != "" {
		status, resp, raw, err = r.doJSONRequest(ctx, http.MethodPost, baseURL+routes.PathFromFHIR, map[string]any{
			"mapping":  route.Mapping,
			"resource": fhirRes,
		})
	} else {
		return &AssertionFailure{Check: "round_trip", Message: "round trip requires a mapped forward route or reverse_route_id"}
	}

	if err != nil {
		return &AssertionFailure{
			Check:   "round_trip",
			Message: fmt.Sprintf("reverse-mapping request failed: %v", err),
		}
	}
	if status != http.StatusOK {
		return &AssertionFailure{
			Check:    "round_trip",
			Expected: http.StatusOK,
			Actual:   status,
			Message:  fmt.Sprintf("reverse-mapping returned HTTP %d: %s", status, strings.TrimSpace(raw)),
		}
	}
	dataMap := resp
	if value, wrapped := resp["data"]; wrapped {
		dataMap, _ = value.(map[string]any)
	}
	if dataMap == nil {
		return &AssertionFailure{Check: "round_trip", Message: "reverse mapping must return a JSON object"}
	}
	// Verify every non-empty mapped field from orig was recovered in dataMap
	var missingKeys []string
	if r.opts.Adapter != nil && route.Mapping != "" {
		if spec, ok := r.opts.Adapter.Mapper().GetSpec(route.Mapping); ok {
			for field := range spec.Fields {
				if hasMappedValue(orig, field) && !hasMappedValue(dataMap, field) {
					missingKeys = append(missingKeys, field)
				}
			}
		}
	}
	if len(missingKeys) > 0 {
		sort.Strings(missingKeys)
		return &AssertionFailure{
			Check:   "round_trip",
			Message: fmt.Sprintf("round-trip lost source field(s): %v", missingKeys),
		}
	}
	return nil
}

func hasMappedValue(record map[string]any, field string) bool {
	value, ok := record[field]
	if !ok {
		value, _ = getJSONPath(record, field)
	}
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text) != ""
	}
	return value != nil
}

func (r *Runner) doJSONRequest(ctx context.Context, method, url string, payload any) (int, map[string]any, string, error) {
	var bodyReader io.Reader
	if payload != nil && method != http.MethodGet {
		b, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, "", err
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, bodyReader)
	if err != nil {
		return 0, nil, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	var resp *http.Response
	if r.opts.BaseURL == "" && r.opts.Handler != nil {
		w := httptest.NewRecorder()
		r.opts.Handler.ServeHTTP(w, req)
		resp = w.Result()
	} else {
		if r.opts.BearerToken != "" {
			req.Header.Set("Authorization", "Bearer "+r.opts.BearerToken)
		}
		resp, err = r.opts.HTTPClient.Do(req)
		if err != nil {
			return 0, nil, "", err
		}
	}
	defer resp.Body.Close()

	const maxResponse = 4 << 20
	rawBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if len(rawBytes) > maxResponse {
		return resp.StatusCode, nil, "", fmt.Errorf("verification response too large")
	}
	if err != nil {
		return resp.StatusCode, nil, "", err
	}
	rawStr := string(rawBytes)
	var parsed map[string]any
	if err := jsonutil.Unmarshal(rawBytes, &parsed); err != nil {
		parsed = nil
	}
	return resp.StatusCode, parsed, rawStr, nil
}

func openConnectorFromConfig(ctx context.Context, cfg *DatabaseConfig) (sources.Connector, error) {
	if cfg.DataFile != "" {
		gen := generic.NewConnector()
		raw, err := os.ReadFile(cfg.DataFile)
		if err != nil {
			return nil, fmt.Errorf("reading data_file %q: %w", cfg.DataFile, err)
		}
		base := strings.TrimSuffix(filepath.Base(cfg.DataFile), filepath.Ext(cfg.DataFile))
		if strings.EqualFold(filepath.Ext(cfg.DataFile), ".csv") {
			if err := gen.LoadCSV(base, bytes.NewReader(raw)); err != nil {
				return nil, err
			}
		} else {
			if err := gen.LoadJSON(base, raw); err != nil {
				return nil, err
			}
		}
		return gen, nil
	}
	if cfg.Dialect == "" || cfg.DSN == "" {
		return nil, fmt.Errorf("database config requires dialect+dsn or data_file")
	}
	return sqlconn.OpenContext(ctx, sqlconn.Dialect(strings.ToLower(cfg.Dialect)), cfg.DSN, cfg.SchemaName)
}

func inferRecordID(rec map[string]any) string {
	for _, key := range []string{"id", "patient_id", "claim_id", "condition_id", "rx_id", "incident_id"} {
		if v, ok := rec[key]; ok && v != nil && fmt.Sprint(v) != "" {
			return fmt.Sprint(v)
		}
	}
	return ""
}

func extractValidationIssues(resp map[string]any) []validation.Issue {
	if resp == nil {
		return nil
	}
	var rawIssues []any
	if valMap, ok := resp["validation"].(map[string]any); ok {
		rawIssues, _ = valMap["issues"].([]any)
	} else if topIssues, ok := resp["issues"].([]any); ok {
		rawIssues = topIssues
	}
	out := make([]validation.Issue, 0, len(rawIssues))
	for _, item := range rawIssues {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		sev, _ := m["severity"].(string)
		code, _ := m["code"].(string)
		path, _ := m["path"].(string)
		msg, _ := m["message"].(string)
		out = append(out, validation.Issue{
			Severity: validation.Severity(sev),
			Code:     code,
			Path:     path,
			Message:  msg,
		})
	}
	return out
}

func extractFHIRValid(resp map[string]any) (bool, bool) {
	if resp == nil {
		return false, false
	}
	if valMap, ok := resp["validation"].(map[string]any); ok {
		if b, ok := valMap["valid"].(bool); ok {
			return b, true
		}
	}
	if b, ok := resp["valid"].(bool); ok {
		return b, true
	}
	return false, false
}

func extractResourceType(resp map[string]any) string {
	if resp == nil {
		return ""
	}
	if resMap, ok := resp["resource"].(map[string]any); ok {
		if rt, ok := resMap["resourceType"].(string); ok {
			return rt
		}
	}
	if rt, ok := resp["resourceType"].(string); ok {
		return rt
	}
	return ""
}

func extractProfileURL(resp map[string]any) string {
	if resp == nil {
		return ""
	}
	if valMap, ok := resp["validation"].(map[string]any); ok {
		if pu, ok := valMap["profile_url"].(string); ok && pu != "" {
			return pu
		}
	}
	if pu, ok := resp["profile_url"].(string); ok && pu != "" {
		return pu
	}
	if resMap, ok := resp["resource"].(map[string]any); ok {
		if meta, ok := resMap["meta"].(map[string]any); ok {
			if profs, ok := meta["profile"].([]any); ok && len(profs) > 0 {
				if s, ok := profs[0].(string); ok {
					return s
				}
			}
		}
	}
	return ""
}

func getJSONPath(root any, path string) (any, bool) {
	cur := root
	for _, part := range strings.Split(path, ".") {
		if part == "" {
			return nil, false
		}
		lb := strings.Index(part, "[")
		if lb < 0 {
			m, ok := cur.(map[string]any)
			if !ok {
				return nil, false
			}
			v, exists := m[part]
			if !exists {
				return nil, false
			}
			cur = v
			continue
		}
		rb := strings.Index(part, "]")
		if rb <= lb {
			return nil, false
		}
		field := part[:lb]
		idxStr := part[lb+1 : rb]
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		arr, ok := m[field].([]any)
		if !ok {
			return nil, false
		}
		if idx, err := strconv.Atoi(idxStr); err == nil {
			if idx < 0 || idx >= len(arr) {
				return nil, false
			}
			cur = arr[idx]
			continue
		}
		// Named slice selector (e.g. identifier[shaNumber])
		sysURI, hasSys := terminology.KenyaIdentifierSystems[idxStr]
		if !hasSys {
			return nil, false
		}
		matched := false
		for _, item := range arr {
			if im, ok := item.(map[string]any); ok && im["system"] == sysURI {
				cur = im
				matched = true
				break
			}
		}
		if !matched {
			return nil, false
		}
	}
	return cur, true
}

var templateField = regexp.MustCompile(`\{\{[^{}]+\}\}`)

func expandTemplate(raw any, rec map[string]any) any {
	s, ok := raw.(string)
	if !ok {
		return raw
	}
	if strings.HasPrefix(s, "{{") && strings.HasSuffix(s, "}}") && strings.Count(s, "{{") == 1 {
		key := strings.TrimSpace(s[2 : len(s)-2])
		if val, exists := rec[key]; exists {
			return val
		}
	}
	return templateField.ReplaceAllStringFunc(s, func(token string) string {
		if val, exists := rec[strings.TrimSpace(token[2:len(token)-2])]; exists {
			return fmt.Sprint(val)
		}
		return token
	})
}

func valuesEqual(a, b any) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return fmt.Sprint(a) == fmt.Sprint(b)
}
