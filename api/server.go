// Package api exposes the Kenya FHIR R4 Integration Engine over HTTP/JSON
// alongside importable predefined domain routes, expectation verification, and
// the embedded Visual Mapping Studio UI.
//
// Built-in Endpoints:
//   - GET  /health                   Service health check
//   - GET  /v1/guides                List all six Kenya DHA Implementation Guides
//   - GET  /v1/profiles?guide=...    List profiles for a guide (or all guides)
//   - GET  /v1/mappings              List registered declarative MappingSpecs
//   - POST /v1/mappings              Register a YAML/JSON MappingSpec (body: {"spec": "..."})
//   - GET  /v1/routes                List built-in and imported predefined domain routes
//   - POST /v1/routes/import         Import a predefined guide pack ("all", "core", ...) or custom YAML/JSON RoutePack
//   - POST /v1/transform/to-fhir     Transform an application record to a validated FHIR R4 resource
//   - POST /v1/transform/from-fhir   Reverse-map a FHIR R4 resource back to application fields
//   - POST /v1/validate              Validate a FHIR R4 resource or Bundle
//   - POST /v1/bundle                Compose and validate a FHIR R4 Bundle
//   - GET  /v1/structuremap?mapping= Export a registered MappingSpec as a FHIR R4 StructureMap
//   - POST /v1/verify/run            Run a verification suite against inline records or configured SourceConnector
//   - GET  /ui/                      Serve the embedded Studio HTML UI
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/villefridus-ii-gitau/kenya-fhir/engine"
	"github.com/villefridus-ii-gitau/kenya-fhir/internal/strictdecode"
	"github.com/villefridus-ii-gitau/kenya-fhir/internal/suggest"
	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
	"github.com/villefridus-ii-gitau/kenya-fhir/routes"
	"github.com/villefridus-ii-gitau/kenya-fhir/ui"
	"github.com/villefridus-ii-gitau/kenya-fhir/verify"
)

// MountOptions configures mounting the Kenya FHIR server and predefined routes
// onto an existing *http.ServeMux.
type MountOptions struct {
	Prefix                   string   // Optional URL prefix such as "/api/fhir"
	PredefinedGuides         []string // Guide packs to import (e.g. ["all"] or ["core", "eclaims"])
	RoutesFile               string   // Optional YAML/JSON RoutePack file path
	AllowConfigurationWrites bool     // Allow HTTP configuration changes and inline Bundle mappings.
	AllowSourceVerification  bool     // Allow verification to read an imported route's configured source table.
	MaxConcurrentRequests    int      // Maximum active requests. Zero uses up to eight CPU slots.
	EnableUI                 bool     // Serve Studio UI at / and /ui/ (default false if omitted unless configured)
}

// Server exposes the Kenya FHIR transformation, validation, bundle, predefined
// route dispatching, verification, and StructureMap engine over HTTP.
type Server struct {
	Adapter     *engine.FHIRAdapter
	mux         *http.ServeMux
	options     MountOptions
	crossOrigin *http.CrossOriginProtection
	slots       chan struct{}

	mu           sync.RWMutex
	imported     []routes.RouteSpec
	byID         map[string]routes.RouteSpec
	byMethodPath map[string]routes.RouteSpec
	byPath       map[string][]routes.RouteSpec
}

// NewServer constructs an HTTP Server bound to an initialized FHIRAdapter.
func NewServer(adapter *engine.FHIRAdapter) *Server {
	s := &Server{
		Adapter:      adapter,
		mux:          http.NewServeMux(),
		crossOrigin:  http.NewCrossOriginProtection(),
		slots:        make(chan struct{}, min(runtime.GOMAXPROCS(0), 8)),
		options:      MountOptions{EnableUI: true},
		byID:         make(map[string]routes.RouteSpec),
		byMethodPath: make(map[string]routes.RouteSpec),
		byPath:       make(map[string][]routes.RouteSpec),
	}
	s.registerBuiltinRoutes()
	return s
}

// Mount creates a Server, imports any requested predefined or file-based routes,
// and mounts it onto mux under opts.Prefix (for example "/api/fhir").
func Mount(mux *http.ServeMux, adapter *engine.FHIRAdapter, opts MountOptions) (*Server, error) {
	if mux == nil {
		return nil, fmt.Errorf("mux is required")
	}
	if adapter == nil {
		return nil, fmt.Errorf("adapter is required")
	}
	if adapter.Validator() == nil {
		return nil, fmt.Errorf("adapter is not initialized; use NewAdapter")
	}
	srv := NewServer(adapter)
	srv.options = opts
	if opts.MaxConcurrentRequests < 0 {
		return nil, fmt.Errorf("MaxConcurrentRequests must be nonnegative")
	}
	if opts.MaxConcurrentRequests > 0 {
		srv.slots = make(chan struct{}, opts.MaxConcurrentRequests)
	}
	if len(opts.PredefinedGuides) > 0 {
		if err := srv.ImportPredefinedRoutes(opts.PredefinedGuides...); err != nil {
			return nil, err
		}
	}
	if opts.RoutesFile != "" {
		if err := srv.ImportRoutesFile(opts.RoutesFile); err != nil {
			return nil, err
		}
	}
	prefix := routes.NormalizePrefix(opts.Prefix)
	if err := validateMountPrefix(prefix); err != nil {
		return nil, err
	}
	var handler http.Handler = srv
	if prefix != "" {
		handler = http.StripPrefix(prefix, srv)
	}
	if err := mountHandler(mux, prefix+"/", handler); err != nil {
		return nil, err
	}
	return srv, nil
}

// ServeMux.Handle reports conflicts by panicking. Keep Mount's error contract
// when registering on a caller-owned mux.
func mountHandler(mux *http.ServeMux, pattern string, handler http.Handler) (err error) {
	defer func() {
		if conflict := recover(); conflict != nil {
			err = fmt.Errorf("mounting HTTP routes at %q: %v", pattern, conflict)
		}
	}()
	mux.Handle(pattern, handler)
	return nil
}

// validateMountPrefix rejects prefixes that would make http.ServeMux panic or
// silently register an unintended wildcard route.
func validateMountPrefix(prefix string) error {
	if prefix == "" {
		return nil
	}
	if !strings.HasPrefix(prefix, "/") || strings.HasPrefix(prefix, "//") || path.Clean(prefix) != prefix ||
		strings.ContainsAny(prefix, "{}?#%\\ \t\r\n") {
		return fmt.Errorf("invalid mount prefix %q", prefix)
	}
	return nil
}

// ServeHTTP dispatches incoming HTTP requests to built-in or imported predefined routes.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s == nil || s.mux == nil || s.crossOrigin == nil || s.slots == nil {
		writeError(w, http.StatusServiceUnavailable, "server is not initialized; use NewServer or Mount")
		return
	}
	if r == nil || r.URL == nil {
		writeError(w, http.StatusBadRequest, "request URL is required")
		return
	}
	if r.URL.Path != routes.PathHealth {
		select {
		case s.slots <- struct{}{}:
			defer func() { <-s.slots }()
		default:
			w.Header().Set("Retry-After", "1")
			w.Header().Set("Cache-Control", "no-store")
			writeError(w, http.StatusServiceUnavailable, "server is busy")
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	s.dispatch(w, r.WithContext(ctx))
}

func (s *Server) dispatch(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if s.Adapter.Validator() == nil && r.URL.Path != routes.PathHealth && r.URL.Path != routes.PathUI {
		writeError(w, http.StatusServiceUnavailable, "adapter is not configured")
		return
	}
	if err := s.crossOrigin.Check(r); err != nil {
		writeError(w, http.StatusForbidden, "cross-origin request denied")
		return
	}
	if len(r.URL.Path) > 2048 {
		writeError(w, http.StatusRequestURITooLong, "path too long")
		return
	}
	if r.ContentLength > maxRequestBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return
	}
	if r.Body == nil {
		r.Body = http.NoBody
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	s.mux.ServeHTTP(w, r)
}

func (s *Server) registerBuiltinRoutes() {
	s.mux.HandleFunc(routes.PathHealth, s.handleHealth)
	s.mux.HandleFunc(routes.PathGuides, s.handleGuides)
	s.mux.HandleFunc(routes.PathProfiles, s.handleProfiles)
	s.mux.HandleFunc(routes.PathMappings, s.handleMappings)
	s.mux.HandleFunc(routes.PathRoutes, s.handleRoutes)
	s.mux.HandleFunc(routes.PathRoutesImport, s.handleRoutesImport)
	s.mux.HandleFunc(routes.PathToFHIR, s.handleToFHIR)
	s.mux.HandleFunc(routes.PathFromFHIR, s.handleFromFHIR)
	s.mux.HandleFunc(routes.PathValidate, s.handleValidate)
	s.mux.HandleFunc(routes.PathBundle, s.handleBundle)
	s.mux.HandleFunc(routes.PathStructureMap, s.handleStructureMap)
	s.mux.HandleFunc(routes.PathVerifyRun, s.handleVerifyRun)
	s.mux.HandleFunc(routes.PathUI, s.handleUI)
	s.mux.HandleFunc("/", s.handleDispatch)
}

// ImportRoutePack validates and registers all routes in pack on the Server.
func (s *Server) ImportRoutePack(pack *routes.RoutePack) error {
	if s == nil || s.byID == nil {
		return fmt.Errorf("server is not initialized; use NewServer or Mount")
	}
	var reg *profiles.Registry
	if s.Adapter != nil {
		reg = s.Adapter.Profiles()
	}
	if reg == nil {
		// Even without an adapter, guide/profile typos must be caught at
		// import time rather than silently imported.
		reg = profiles.NewRegistry()
	}
	if err := routes.ValidatePack(pack, reg); err != nil {
		return err
	}

	prefix := routes.NormalizePrefix(pack.Prefix)
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, r := range pack.Routes {
		cp := r
		cp.Path = routes.JoinPath(prefix, r.Path)
		cp.Method = strings.ToUpper(strings.TrimSpace(cp.Method))
		cp.Mode = routes.RouteMode(strings.ToLower(strings.TrimSpace(string(cp.Mode))))
		if _, dupID := s.byID[cp.ID]; dupID {
			return fmt.Errorf("route id %q is already imported", cp.ID)
		}
		key := cp.Method + " " + cp.Path
		if _, dupPath := s.byMethodPath[key]; dupPath {
			return fmt.Errorf("route %s is already imported", key)
		}
	}

	for _, r := range pack.Routes {
		cp := r
		cp.Path = routes.JoinPath(prefix, r.Path)
		cp.Method = strings.ToUpper(strings.TrimSpace(cp.Method))
		cp.Mode = routes.RouteMode(strings.ToLower(strings.TrimSpace(string(cp.Mode))))
		key := cp.Method + " " + cp.Path
		s.imported = append(s.imported, cp)
		s.byID[cp.ID] = cp
		s.byMethodPath[key] = cp
		s.byPath[cp.Path] = append(s.byPath[cp.Path], cp)
	}
	return nil
}

// ImportPredefinedRoutes imports the requested Kenya DHA guide route packs
// ("all", "core", "eclaims", "kps", "erx", "ems", "nccp") atomically.
func (s *Server) ImportPredefinedRoutes(names ...string) error {
	combined := routes.RoutePack{Name: "predefined"}
	for _, name := range names {
		clean := strings.TrimSpace(name)
		if clean == "" || strings.EqualFold(clean, "none") {
			continue
		}
		pack, err := routes.PredefinedPack(clean)
		if err != nil {
			return err
		}
		combined.Routes = append(combined.Routes, pack.Routes...)
	}
	if len(combined.Routes) == 0 {
		return nil
	}
	return s.ImportRoutePack(&combined)
}

// ImportRoutesFile loads a YAML or JSON RoutePack from path and imports it.
func (s *Server) ImportRoutesFile(path string) error {
	pack, err := routes.LoadRoutePackFile(path)
	if err != nil {
		return err
	}
	return s.ImportRoutePack(pack)
}

// ImportedRoutes returns a copy of all imported predefined or custom domain routes.
func (s *Server) ImportedRoutes() []routes.RouteSpec {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]routes.RouteSpec, len(s.imported))
	copy(out, s.imported)
	return out
}

// AllRoutes returns both built-in adapter routes and imported domain routes.
func (s *Server) AllRoutes() []routes.RouteSpec {
	builtin := routes.BuiltinAdapterRoutes()
	imported := s.ImportedRoutes()
	out := make([]routes.RouteSpec, 0, len(builtin)+len(imported))
	out = append(out, builtin...)
	out = append(out, imported...)
	return out
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if !allowGET(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "service": "kenya-fhir"})
}

func (s *Server) handleGuides(w http.ResponseWriter, r *http.Request) {
	if !allowGET(w, r) {
		return
	}
	guides := s.Adapter.Profiles().ListGuides()
	writeJSON(w, http.StatusOK, map[string]any{"guides": guides})
}

func (s *Server) handleProfiles(w http.ResponseWriter, r *http.Request) {
	if !allowGET(w, r) {
		return
	}
	if rejectUnknownQuery(w, r, "guide") {
		return
	}
	guideName := strings.TrimSpace(r.URL.Query().Get("guide"))
	if guideName != "" {
		if _, err := s.Adapter.Profiles().ResolveGuide(guideName); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	guide := profiles.GuideID(guideName)
	profs := s.Adapter.Profiles().ListProfiles(guide)
	writeJSON(w, http.StatusOK, map[string]any{"profiles": profs})
}

func (s *Server) handleMappings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"mappings": s.Adapter.Mapper().ListSpecs()})
	case http.MethodPost:
		if !s.options.AllowConfigurationWrites {
			writeError(w, http.StatusForbidden, "remote mapping registration is disabled")
			return
		}
		var body struct {
			Spec string `json:"spec"`
		}
		if !decodeBody(w, r, &body) {
			return
		}
		spec, err := s.Adapter.RegisterMapping([]byte(body.Spec))
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"mapping": spec})
	default:
		methodNotAllowed(w, "method not allowed", http.MethodGet, http.MethodPost)
	}
}

func (s *Server) handleRoutes(w http.ResponseWriter, r *http.Request) {
	if !allowGET(w, r) {
		return
	}
	builtin := routes.BuiltinAdapterRoutes()
	imported := s.ImportedRoutes()
	all := make([]routes.RouteSpec, 0, len(builtin)+len(imported))
	all = append(all, builtin...)
	all = append(all, imported...)
	writeJSON(w, http.StatusOK, map[string]any{
		"builtin":  builtin,
		"imported": imported,
		"routes":   all,
	})
}

func (s *Server) handleRoutesImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST required", http.MethodPost)
		return
	}
	if !s.options.AllowConfigurationWrites {
		writeError(w, http.StatusForbidden, "remote route import is disabled")
		return
	}
	var req struct {
		Pack   string   `json:"pack"`
		Guides []string `json:"guides"`
		Spec   string   `json:"spec"`
	}
	if !decodeBody(w, r, &req) {
		return
	}

	selectors := 0
	for _, set := range []bool{req.Spec != "", len(req.Guides) > 0, req.Pack != ""} {
		if set {
			selectors++
		}
	}
	if selectors > 1 {
		writeError(w, http.StatusBadRequest, "provide only one of 'pack', 'guides' or 'spec'")
		return
	}

	switch {
	case req.Spec != "":
		pack, err := routes.ParseRoutePack([]byte(req.Spec))
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.ImportRoutePack(pack); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	case len(req.Guides) > 0:
		if err := s.ImportPredefinedRoutes(req.Guides...); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	case req.Pack != "":
		if err := s.ImportPredefinedRoutes(req.Pack); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	default:
		writeError(w, http.StatusBadRequest, "provide 'pack', 'guides', or 'spec'")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{"imported": s.ImportedRoutes()})
}

func (s *Server) handleToFHIR(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST required", http.MethodPost)
		return
	}
	var req struct {
		Mapping string         `json:"mapping"`
		Record  map[string]any `json:"record"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Mapping) == "" {
		writeError(w, http.StatusBadRequest, "mapping is required")
		return
	}
	if req.Record == nil {
		writeError(w, http.StatusBadRequest, "record is required")
		return
	}
	res, err := s.Adapter.ToFHIRContext(r.Context(), req.Mapping, req.Record)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleFromFHIR(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST required", http.MethodPost)
		return
	}
	var req struct {
		Mapping  string         `json:"mapping"`
		Resource map[string]any `json:"resource"`
		Strict   bool           `json:"strict"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Mapping) == "" {
		writeError(w, http.StatusBadRequest, "mapping is required")
		return
	}
	if req.Resource == nil {
		writeError(w, http.StatusBadRequest, "resource is required")
		return
	}
	out, err := s.Adapter.FromFHIRContext(r.Context(), req.Mapping, req.Resource, req.Strict)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": out})
}

func (s *Server) handleValidate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST required", http.MethodPost)
		return
	}
	var req struct {
		Guide    profiles.GuideID `json:"guide"`
		Version  string           `json:"version"`
		Profile  string           `json:"profile"`
		Resource map[string]any   `json:"resource"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	if req.Resource == nil {
		writeError(w, http.StatusBadRequest, "resource is required")
		return
	}
	res := s.Adapter.ValidateForGuide(r.Context(), req.Guide, req.Version, req.Profile, req.Resource)
	writeJSON(w, http.StatusOK, res)
}

type bundleRequest struct {
	Type        string              `json:"type"`
	UseUUIDs    bool                `json:"use_uuids"`
	FullURLBase string              `json:"full_url_base"`
	ResolveRefs bool                `json:"resolve_refs"`
	Items       []engine.BundleItem `json:"items"`
}

func (s *Server) handleBundle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST required", http.MethodPost)
		return
	}
	var req bundleRequest
	if decodeBody(w, r, &req) {
		s.composeBundle(w, r, req)
	}
}

func (s *Server) composeBundle(w http.ResponseWriter, r *http.Request, req bundleRequest) {
	if len(req.Items) == 0 {
		writeError(w, http.StatusBadRequest, "items is required and must contain at least one bundle item")
		return
	}
	if !s.options.AllowConfigurationWrites {
		for _, item := range req.Items {
			if len(item.Mapping) > 0 {
				writeError(w, http.StatusForbidden, "inline HTTP mapping is disabled; use a registered MappingName or a Resource")
				return
			}
		}
	}
	bundle, valRes, err := s.Adapter.ComposeBundleContext(r.Context(), engine.BundleOptions{
		Type:        req.Type,
		UseUUIDs:    req.UseUUIDs,
		FullURLBase: req.FullURLBase,
		ResolveRefs: req.ResolveRefs,
	}, req.Items)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"bundle": bundle, "validation": valRes})
}

func (s *Server) handleStructureMap(w http.ResponseWriter, r *http.Request) {
	if !allowGET(w, r) {
		return
	}
	if rejectUnknownQuery(w, r, "mapping") {
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("mapping"))
	if name == "" {
		writeError(w, http.StatusBadRequest, "mapping query parameter is required")
		return
	}
	sm, err := s.Adapter.ExportStructureMap(name)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sm)
}

func (s *Server) handleVerifyRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST required", http.MethodPost)
		return
	}
	var suite verify.VerifySuite
	if !decodeBody(w, r, &suite) {
		return
	}
	if suite.Database != nil {
		writeError(w, http.StatusBadRequest, "external database DSN/data_file cannot be supplied over HTTP; configure Adapter.SourceConnector or pass inline records")
		return
	}
	if len(suite.Cases) == 0 {
		writeError(w, http.StatusBadRequest, "suite must include at least one test case")
		return
	}

	// HTTP verification can invoke only imported data routes. The CLI runner is
	// the trusted entry point for arbitrary paths, tables and database connections.
	available := s.ImportedRoutes()
	byID := make(map[string]routes.RouteSpec, len(available))
	for _, rt := range available {
		byID[rt.ID] = rt
	}
	opts := verify.Options{Handler: http.HandlerFunc(s.dispatch), Adapter: s.Adapter, Routes: available}
	total := 0
	for i := range suite.Cases {
		tc := &suite.Cases[i]
		rt, ok := byID[tc.RouteID]
		if !ok || tc.Path != "" || tc.Method != "" || (tc.Expect.ReverseRouteID != "" && byID[tc.Expect.ReverseRouteID].Mode != routes.ModeFromFHIR) {
			writeError(w, http.StatusBadRequest, "verification requires imported route IDs")
			return
		}
		n := len(tc.Records)
		if n == 0 {
			if !s.options.AllowSourceVerification || rt.SourceTable == "" || (tc.Table != "" && tc.Table != rt.SourceTable) {
				writeError(w, http.StatusForbidden, "source verification is disabled for this table")
				return
			}
			if tc.Limit <= 0 {
				tc.Limit = 100
			}
			opts.Connector = s.Adapter.SourceConnector()
			n = tc.Limit
		}
		if n > 200-total {
			writeError(w, http.StatusBadRequest, "HTTP verification is limited to 200 records")
			return
		}
		total += n
	}
	runner := verify.NewRunner(opts)
	report, err := runner.RunSuite(r.Context(), &suite)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleDispatch(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if path == "/" || strings.HasPrefix(path, routes.PathUI) {
		s.handleUI(w, r)
		return
	}

	s.mu.RLock()
	rt, matched := s.byMethodPath[r.Method+" "+path]
	pathRoutes := s.byPath[path]
	s.mu.RUnlock()

	if matched {
		s.executeImportedRoute(w, r, rt)
		return
	}

	if len(pathRoutes) > 0 {
		allowed := make([]string, 0, len(pathRoutes))
		for _, pr := range pathRoutes {
			allowed = append(allowed, pr.Method)
		}
		sort.Strings(allowed)
		w.Header().Set("Allow", strings.Join(allowed, ", "))
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{
			"error":           fmt.Sprintf("method %s not allowed on %s", r.Method, path),
			"allowed_methods": allowed,
		})
		return
	}

	// Unknown route: suggest closest built-in or imported path to prevent typos
	all := s.AllRoutes()
	candidates := make([]string, 0, len(all))
	for _, item := range all {
		candidates = append(candidates, item.Path)
	}
	suggestion := routes.SuggestClosestPath(path, candidates)
	resp := map[string]any{
		"error":                     fmt.Sprintf("route not found: %s %s", r.Method, path),
		"available_routes_endpoint": routes.PathRoutes,
	}
	if suggestion != "" {
		resp["suggestion"] = suggestion
	}
	writeJSON(w, http.StatusNotFound, resp)
}

func (s *Server) executeImportedRoute(w http.ResponseWriter, r *http.Request, rt routes.RouteSpec) {
	if rt.Mode == routes.ModeBundle {
		var req bundleRequest
		if decodeBody(w, r, &req) {
			req.UseUUIDs, req.ResolveRefs = true, true
			req.FullURLBase = ""
			s.composeBundle(w, r, req)
		}
		return
	}
	var body map[string]any
	if !decodeBody(w, r, &body) {
		return
	}

	switch rt.Mode {
	case routes.ModeToFHIR:
		rec := body
		if wrapped, ok := body["record"].(map[string]any); ok {
			if len(body) > 1 {
				writeError(w, http.StatusBadRequest, "ambiguous body: send either the record fields directly or a single {\"record\": {...}} wrapper")
				return
			}
			rec = wrapped
		}
		res, err := s.Adapter.ToFHIRContext(r.Context(), rt.Mapping, rec)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		if rt.Strict && !res.Validation.Valid {
			writeJSON(w, http.StatusUnprocessableEntity, res)
			return
		}
		writeJSON(w, http.StatusOK, res)

	case routes.ModeFromFHIR:
		resPayload := body
		if wrapped, ok := body["resource"].(map[string]any); ok {
			if len(body) > 1 {
				writeError(w, http.StatusBadRequest, "ambiguous body: send either the resource fields directly or a single {\"resource\": {...}} wrapper")
				return
			}
			resPayload = wrapped
		}
		out, err := s.Adapter.FromFHIRContext(r.Context(), rt.Mapping, resPayload, rt.Strict)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"data": out})

	case routes.ModeValidate:
		resPayload := body
		if wrapped, ok := body["resource"].(map[string]any); ok {
			if len(body) > 1 {
				writeError(w, http.StatusBadRequest, "ambiguous body: send either the resource fields directly or a single {\"resource\": {...}} wrapper")
				return
			}
			resPayload = wrapped
		}
		valRes := s.Adapter.ValidateForGuide(r.Context(), rt.Guide, rt.Version, rt.Profile, resPayload)
		writeJSON(w, http.StatusOK, valRes)

	}
}

func (s *Server) handleUI(w http.ResponseWriter, r *http.Request) {
	if !allowGET(w, r) {
		return
	}
	if !s.options.EnableUI {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(ui.IndexHTML))
}

func methodNotAllowed(w http.ResponseWriter, message string, allowed ...string) {
	w.Header().Set("Allow", strings.Join(allowed, ", "))
	writeError(w, http.StatusMethodNotAllowed, message)
}

func allowGET(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return true
	}
	w.Header().Set("Allow", "GET, HEAD")
	writeError(w, http.StatusMethodNotAllowed, "GET required")
	return false
}

func writeJSON(w http.ResponseWriter, code int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"error": msg})
}

const maxRequestBytes = 4 << 20

// decodeBody decodes a request body strictly: unknown or misspelled fields
// (and duplicate keys) are rejected with the offending field named, so a
// body like {"guid":"erx",...} cannot silently fall back to defaults.
func decodeBody[T any](w http.ResponseWriter, r *http.Request, dst *T) bool {
	if ct := r.Header.Get("Content-Type"); ct != "" {
		media := strings.ToLower(strings.TrimSpace(strings.Split(ct, ";")[0]))
		if media != "application/json" && media != "application/fhir+json" {
			writeError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
			return false
		}
	}
	object := dst
	err := strictdecode.Reader(r.Body, &object)
	if err == nil && object != nil {
		return true
	}
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
	case err != nil && (strings.Contains(err.Error(), "unknown field") || strings.Contains(err.Error(), "duplicate key") || strings.Contains(err.Error(), "cannot unmarshal")):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusBadRequest, "expected a single JSON object")
	}
	return false
}

// rejectUnknownQuery reports a 400 when the request carries a query parameter
// outside the allowed set, with a "did you mean" hint for near misses. A
// mistyped parameter such as ?guid=core must not be silently ignored.
func rejectUnknownQuery(w http.ResponseWriter, r *http.Request, allowed ...string) bool {
	keys := make([]string, 0, len(r.URL.Query()))
	for key := range r.URL.Query() {
		if !slices.Contains(allowed, key) {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return false
	}
	sort.Strings(keys)
	writeError(w, http.StatusBadRequest, fmt.Sprintf("unknown query parameter %q%s", keys[0], suggest.Hint(keys[0], allowed)))
	return true
}
