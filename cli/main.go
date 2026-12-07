// Command kenya-fhir provides a CLI for inspecting Kenya DHA Implementation Guides,
// auditing official FHIR NPM packages, listing/importing predefined HTTP routes,
// transforming application records to and from FHIR R4, validating resources/Bundles,
// verifying database-backed API expectations, exporting StructureMaps, and serving
// the REST API and Studio UI.
package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/gofhir/validator/v2/pkg/logger"

	"github.com/villefridus-ii-gitau/kenya-fhir/api"
	"github.com/villefridus-ii-gitau/kenya-fhir/engine"
	"github.com/villefridus-ii-gitau/kenya-fhir/internal/jsonutil"
	"github.com/villefridus-ii-gitau/kenya-fhir/internal/strictdecode"
	"github.com/villefridus-ii-gitau/kenya-fhir/internal/suggest"
	"github.com/villefridus-ii-gitau/kenya-fhir/profiles"
	"github.com/villefridus-ii-gitau/kenya-fhir/routes"
	_ "github.com/villefridus-ii-gitau/kenya-fhir/sources/sql/drivers"
	"github.com/villefridus-ii-gitau/kenya-fhir/verify"
)

var commandNames = []string{
	"guides", "profiles", "routes", "audit-package", "to-fhir", "from-fhir",
	"validate", "validate-stream", "verify", "structuremap", "serve",
}

// newFlagSet returns a FlagSet whose parse errors are reported by parseFlags
// (with a "did you mean" hint for misspelled flags) instead of by the flag
// package's default exit path.
func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

func parseFlags(fs *flag.FlagSet, args []string) {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fs.SetOutput(os.Stdout)
			fs.Usage()
			os.Exit(0)
		}
		fs.SetOutput(os.Stderr)
		fmt.Fprintf(os.Stderr, "error: %v%s\n", err, flagHint(fs, err))
		fs.Usage()
		os.Exit(2)
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "error: unexpected argument(s) %s for %q; %s takes flags only\n",
			strings.Join(fs.Args(), " "), fs.Name(), fs.Name())
		os.Exit(2)
	}
}

func flagHint(fs *flag.FlagSet, err error) string {
	name, ok := strings.CutPrefix(err.Error(), "flag provided but not defined: -")
	if !ok {
		return ""
	}
	var names []string
	fs.VisitAll(func(f *flag.Flag) { names = append(names, "-"+f.Name) })
	return suggest.Hint("-"+name, names)
}

func main() {
	logger.Default().SetLevel(logger.LevelNone)
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usageText)
		os.Exit(1)
	}

	cmd := strings.ToLower(strings.TrimSpace(os.Args[1]))
	if cmd == "-h" || cmd == "--help" || cmd == "help" {
		fmt.Print(usageText)
		return
	}
	switch cmd {
	case "guides":
		if len(os.Args) > 2 {
			fmt.Fprintf(os.Stderr, "error: unexpected argument(s) %s for \"guides\"; guides takes no arguments\n", strings.Join(os.Args[2:], " "))
			os.Exit(2)
		}
		reg := profiles.NewRegistry()
		out, _ := json.MarshalIndent(reg.ListGuides(), "", "  ")
		fmt.Println(string(out))

	case "profiles":
		fs := newFlagSet("profiles")
		guide := fs.String("guide", "core", "DHA guide module (core, eclaims, kps, erx, ems, nccp)")
		parseFlags(fs, os.Args[2:])
		reg := profiles.NewRegistry()
		desc, err := reg.ResolveGuide(*guide)
		must(err)
		out, _ := json.MarshalIndent(reg.ListProfiles(desc.ID), "", "  ")
		fmt.Println(string(out))

	case "routes":
		fs := newFlagSet("routes")
		packName := fs.String("pack", "all", "Predefined route pack (all, core, eclaims, kps, erx, ems, nccp)")
		routesFile := fs.String("routes-file", "", "Optional custom YAML/JSON route pack file")
		parseFlags(fs, os.Args[2:])
		if *routesFile != "" {
			pack, err := routes.LoadRoutePackFile(*routesFile)
			must(err)
			must(routes.ValidatePack(pack, profiles.NewRegistry()))
			out, _ := json.MarshalIndent(pack, "", "  ")
			fmt.Println(string(out))
			return
		}
		pack, err := routes.PredefinedPack(*packName)
		must(err)
		out, _ := json.MarshalIndent(map[string]any{
			"builtin":    routes.BuiltinAdapterRoutes(),
			"predefined": pack,
		}, "", "  ")
		fmt.Println(string(out))

	case "audit-package":
		fs := newFlagSet("audit-package")
		guide := fs.String("guide", "core", "DHA guide module")
		online := fs.Bool("online", false, "Fetch live package.tgz from fhir.dha.go.ke")
		cacheDir := fs.String("cache", ".dha-cache", "Local package cache directory")
		parseFlags(fs, os.Args[2:])
		reg := profiles.NewRegistry()
		if *online {
			pm := profiles.NewPackageManager(reg, *cacheDir)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			res, err := pm.FetchOfficialPackage(ctx, profiles.GuideID(*guide))
			must(err)
			out, _ := json.MarshalIndent(res, "", "  ")
			fmt.Println(string(out))
		} else {
			desc, err := reg.ResolveGuide(*guide)
			must(err)
			out, _ := json.MarshalIndent(map[string]any{
				"descriptor":      desc,
				"upstream_issues": reg.IssuesForGuide(desc.ID),
			}, "", "  ")
			fmt.Println(string(out))
		}

	case "to-fhir":
		fs := newFlagSet("to-fhir")
		strict := fs.Bool("strict", false, "Reject resources that fail profile validation")
		guide := fs.String("guide", "core", "DHA guide module")
		version := fs.String("version", "", "Guide version")
		mappingsDir := fs.String("mappings", "./examples/mappings", "Mappings directory")
		mappingName := fs.String("mapping", "", "Mapping name")
		inputPath := fs.String("input", "", "Input JSON record file")
		parseFlags(fs, os.Args[2:])
		if *mappingName == "" || *inputPath == "" {
			must(fmt.Errorf("--mapping and --input are required"))
		}
		adapter, err := engine.NewAdapter(engine.Config{
			StrictValidation: *strict,
			Guide:            profiles.GuideID(*guide),
			Version:          *version,
			MappingsDir:      *mappingsDir,
		})
		must(err)
		raw, err := os.ReadFile(*inputPath)
		must(err)
		var rec map[string]any
		must(jsonutil.Unmarshal(raw, &rec))
		res, err := adapter.ToFHIR(*mappingName, rec)
		must(err)
		out, _ := json.MarshalIndent(res, "", "  ")
		fmt.Println(string(out))
		if !res.Validation.Valid {
			os.Exit(2)
		}

	case "from-fhir":
		fs := newFlagSet("from-fhir")
		strict := fs.Bool("strict", false, "Validate before reverse mapping")
		guide := fs.String("guide", "core", "DHA guide module")
		mappingsDir := fs.String("mappings", "./examples/mappings", "Mappings directory")
		mappingName := fs.String("mapping", "", "Mapping name")
		inputPath := fs.String("input", "", "Input FHIR JSON file")
		parseFlags(fs, os.Args[2:])
		if *mappingName == "" || *inputPath == "" {
			must(fmt.Errorf("--mapping and --input are required"))
		}
		adapter, err := engine.NewAdapter(engine.Config{
			StrictValidation: *strict,
			Guide:            profiles.GuideID(*guide),
			MappingsDir:      *mappingsDir,
		})
		must(err)
		raw, err := os.ReadFile(*inputPath)
		must(err)
		outMap, err := adapter.FromFHIR(*mappingName, raw)
		must(err)
		out, _ := json.MarshalIndent(outMap, "", "  ")
		fmt.Println(string(out))

	case "validate-stream":
		parseFlags(newFlagSet("validate-stream"), os.Args[2:])
		adapter, err := engine.NewAdapter(engine.Config{})
		must(err)
		scanner := bufio.NewScanner(os.Stdin)
		scanner.Buffer(make([]byte, 64<<10), (4<<20)+1)
		out := json.NewEncoder(os.Stdout)
		for scanner.Scan() {
			var req struct {
				Guide    profiles.GuideID `json:"guide"`
				Version  string           `json:"version"`
				Profile  string           `json:"profile"`
				Resource map[string]any   `json:"resource"`
			}
			if err := strictdecode.JSON(scanner.Bytes(), &req); err != nil {
				must(out.Encode(map[string]any{"error": "invalid JSON validation request: " + err.Error()}))
				continue
			}
			if req.Guide == "" {
				req.Guide = profiles.GuideCore
			}
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			result := adapter.Validator().ValidateContext(ctx, req.Guide, req.Version, req.Profile, req.Resource)
			cancel()
			must(out.Encode(result))
		}
		must(scanner.Err())
	case "validate":
		fs := newFlagSet("validate")
		guide := fs.String("guide", "core", "DHA guide module")
		version := fs.String("version", "", "Guide version")
		profile := fs.String("profile", "", "Target profile ID or canonical URL")
		inputPath := fs.String("input", "", "Input FHIR JSON file")
		parseFlags(fs, os.Args[2:])
		if *inputPath == "" {
			must(fmt.Errorf("--input is required"))
		}
		adapter, err := engine.NewAdapter(engine.Config{
			Guide:   profiles.GuideID(*guide),
			Version: *version,
		})
		must(err)
		raw, err := os.ReadFile(*inputPath)
		must(err)
		var resMap map[string]any
		must(jsonutil.Unmarshal(raw, &resMap))
		valRes := adapter.Validate(resMap, *profile)
		out, _ := json.MarshalIndent(valRes, "", "  ")
		fmt.Println(string(out))
		if !valRes.Valid {
			os.Exit(2)
		}

	case "verify":
		fs := newFlagSet("verify")
		suitePath := fs.String("suite", "", "YAML/JSON verification suite file")
		mappingsDir := fs.String("mappings", "./examples/mappings", "Mappings directory")
		routesOpt := fs.String("routes", "all", "Predefined route packs to import (comma-separated or 'all')")
		routesFile := fs.String("routes-file", "", "Optional custom YAML/JSON route pack file")
		baseURL := fs.String("base-url", "", "Optional live server URL (runs in-process if omitted)")
		dbDialect := fs.String("db-dialect", "", "Database dialect override (sqlite, postgres, mysql)")
		dbDSN := fs.String("db-dsn", "", "Database DSN override")
		dbSchema := fs.String("db-schema", "", "Optional SQL schema name")
		dataFile := fs.String("data-file", "", "Optional CSV or JSON data file override")
		routeID := fs.String("route", "", "Quick mode: predefined route ID (e.g. core.patient.to_fhir)")
		table := fs.String("table", "", "Quick mode: source table/collection name")
		limit := fs.Int("limit", 50, "Quick mode: max rows to test")
		roundTrip := fs.Bool("round-trip", false, "Quick mode: also test reverse mapping round-trip")
		asJSON := fs.Bool("json", false, "Print verification report as JSON")
		parseFlags(fs, os.Args[2:])

		adapter, err := engine.NewAdapter(engine.Config{
			Guide:       profiles.GuideCore,
			MappingsDir: *mappingsDir,
		})
		must(err)

		srv := api.NewServer(adapter)
		for _, p := range strings.Split(*routesOpt, ",") {
			if err := srv.ImportPredefinedRoutes(p); err != nil {
				must(err)
			}
		}
		if *routesFile != "" {
			must(srv.ImportRoutesFile(*routesFile))
		}

		runner := verify.NewRunner(verify.Options{
			BaseURL:     *baseURL,
			BearerToken: os.Getenv("KENYA_FHIR_API_TOKEN"),
			Handler:     srv,
			Adapter:     adapter,
			Routes:      srv.AllRoutes(),
		})

		var suite *verify.VerifySuite
		if *suitePath != "" {
			suite, err = verify.LoadSuiteFile(*suitePath)
			must(err)
		} else if *routeID != "" {
			valid := true
			tbl := *table
			if tbl == "" && *dataFile != "" {
				tbl = strings.TrimSuffix(filepath.Base(*dataFile), filepath.Ext(*dataFile))
			}
			suite = &verify.VerifySuite{
				Name: "quick:" + *routeID,
				Cases: []verify.TestCase{
					{
						Name:    *routeID,
						RouteID: *routeID,
						Table:   tbl,
						Limit:   *limit,
						Expect: verify.Expectation{
							StatusCode: http.StatusOK,
							FHIRValid:  &valid,
							RoundTrip:  *roundTrip,
						},
					},
				},
			}
		} else {
			must(fmt.Errorf("--suite or --route is required"))
		}

		if *dbDialect != "" || *dbDSN != "" || *dbSchema != "" || *dataFile != "" {
			if suite.Database == nil {
				suite.Database = &verify.DatabaseConfig{}
			}
			if *dbDialect != "" {
				suite.Database.Dialect = *dbDialect
			}
			if *dbDSN != "" {
				suite.Database.DSN = *dbDSN
			}
			if *dbSchema != "" {
				suite.Database.SchemaName = *dbSchema
			}
			if *dataFile != "" {
				suite.Database.DataFile = *dataFile
			}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		report, err := runner.RunSuite(ctx, suite)
		must(err)

		if *asJSON {
			out, _ := json.MarshalIndent(report, "", "  ")
			fmt.Println(string(out))
		} else {
			fmt.Print(report.FormatText())
		}
		if !report.Passed {
			os.Exit(2)
		}

	case "structuremap":
		fs := newFlagSet("structuremap")
		mappingsDir := fs.String("mappings", "./examples/mappings", "Mappings directory")
		mappingName := fs.String("mapping", "", "Mapping name")
		parseFlags(fs, os.Args[2:])
		if *mappingName == "" {
			must(fmt.Errorf("--mapping is required"))
		}
		adapter, err := engine.NewAdapter(engine.Config{MappingsDir: *mappingsDir})
		must(err)
		sm, err := adapter.ExportStructureMap(*mappingName)
		must(err)
		out, _ := json.MarshalIndent(sm, "", "  ")
		fmt.Println(string(out))

	case "serve":
		fs := newFlagSet("serve")
		warm := fs.String("warm-guides", "", "Comma-separated guides to load before listening, or all")
		strict := fs.Bool("strict", false, "Reject invalid resources on transform routes")
		cert := fs.String("tls-cert", "", "TLS certificate chain (PEM)")
		key := fs.String("tls-key", "", "TLS private key (PEM)")
		allowWrites := fs.Bool("allow-config-writes", false, "Allow HTTP clients to modify routes and mappings")
		addr := fs.String("addr", "127.0.0.1:8080", "HTTP listen address")
		mappingsDir := fs.String("mappings", "./examples/mappings", "Mappings directory")
		guide := fs.String("guide", "core", "Default DHA guide module")
		routesOpt := fs.String("routes", "all", "Predefined route packs to import (comma-separated, 'all', or 'none')")
		routesFile := fs.String("routes-file", "", "Optional custom YAML/JSON route pack file")
		parseFlags(fs, os.Args[2:])
		adapter, err := engine.NewAdapter(engine.Config{
			StrictValidation: *strict,
			Guide:            profiles.GuideID(*guide),
			MappingsDir:      *mappingsDir,
		})
		must(err)
		if *warm != "" {
			ids := strings.Split(*warm, ",")
			if *warm == "all" {
				ids = nil
				for _, g := range adapter.Profiles().ListGuides() {
					ids = append(ids, string(g.ID))
				}
			}
			for _, id := range ids {
				must(adapter.Validator().PrepareGuide(context.Background(), profiles.GuideID(strings.TrimSpace(id)), ""))
			}
		}
		mux := http.NewServeMux()
		_, err = api.Mount(mux, adapter, api.MountOptions{
			PredefinedGuides: strings.Split(*routesOpt, ","), RoutesFile: *routesFile,
			EnableUI: true, AllowConfigurationWrites: *allowWrites,
		})
		must(err)
		warnUnknownKenyaEnv()
		token := os.Getenv("KENYA_FHIR_API_TOKEN")
		host, _, err := net.SplitHostPort(*addr)
		must(err)
		tlsEnabled := *cert != "" && *key != ""
		if (*cert == "") != (*key == "") {
			must(fmt.Errorf("provide both --tls-cert and --tls-key"))
		}
		if !loopbackHost(host) && (!tlsEnabled || token == "") {
			must(fmt.Errorf("a non-loopback listener requires TLS and KENYA_FHIR_API_TOKEN"))
		}
		server := &http.Server{Addr: *addr, Handler: serveHandler(mux, token, loopbackHost(host)),
			ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10,
			TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12},
		}
		fmt.Fprintf(os.Stderr, "kenya-fhir listening on %s\n", *addr)
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		serveErr := make(chan error, 1)
		go func() {
			if tlsEnabled {
				serveErr <- server.ListenAndServeTLS(*cert, *key)
				return
			}
			serveErr <- server.ListenAndServe()
		}()
		select {
		case err := <-serveErr:
			must(err)
		case <-ctx.Done():
			stop()
			drainCtx, cancel := context.WithTimeout(context.Background(), server.WriteTimeout)
			defer cancel()
			if err := server.Shutdown(drainCtx); err != nil {
				_ = server.Close()
				must(err)
			}
			if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
				must(err)
			}
		}

	default:
		fmt.Fprintf(os.Stderr, "error: unknown command %q%s\n\n", cmd, suggest.Hint(cmd, commandNames))
		fmt.Fprint(os.Stderr, usageText)
		os.Exit(2)
	}
}

// warnUnknownKenyaEnv warns about KENYA_FHIR_* variables that match no
// setting this CLI reads, so a typo such as KENYA_FHIR_API_TOKN does not
// silently leave authentication off on a loopback listener.
func warnUnknownKenyaEnv() {
	known := []string{"KENYA_FHIR_API_TOKEN", "KENYA_FHIR_PACKAGE_CACHE", "KENYA_FHIR_CLI"}
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(key, "KENYA_FHIR_") && !slices.Contains(known, key) {
			fmt.Fprintf(os.Stderr, "warning: unrecognized environment variable %s%s; settings use KENYA_FHIR_API_TOKEN and KENYA_FHIR_PACKAGE_CACHE\n",
				key, suggest.Hint(key, known))
		}
	}
}

func loopbackHost(host string) bool {
	ip, _ := netip.ParseAddr(host)
	return ip.IsLoopback() || strings.EqualFold(host, "localhost")
}

// requestIsLocal checks the TCP peer and the requested authority. A local
// peer alone also matches a browser connection after DNS rebinding.
func requestIsLocal(r *http.Request) bool {
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip, err := netip.ParseAddr(peer)
	if err != nil || !ip.IsLoopback() {
		return false
	}
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
		if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
			host = host[1 : len(host)-1]
		}
	}
	return loopbackHost(host)
}

func serveHandler(next http.Handler, token string, local bool) http.Handler {
	expected := sha256.Sum256([]byte(token))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if local && token == "" && !requestIsLocal(r) {
			http.Error(w, "loopback listener requires a local peer and Host", http.StatusForbidden)
			return
		}
		if token != "" {
			scheme, value, hasScheme := strings.Cut(r.Header.Get("Authorization"), " ")
			actual := sha256.Sum256([]byte(value))
			if !hasScheme || !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare(actual[:], expected[:]) != 1 {
				w.Header().Set("WWW-Authenticate", "Bearer")
				http.Error(w, "authentication required", http.StatusUnauthorized)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func must(err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

const usageText = `kenya-fhir — Kenya Digital Health Agency (DHA) FHIR R4 Integration CLI

Usage:
  kenya-fhir guides
  kenya-fhir profiles --guide core
  kenya-fhir routes [--pack all|core|eclaims|kps|erx|ems|nccp] [--routes-file pack.yaml]
  kenya-fhir audit-package --guide core [--online]
  kenya-fhir to-fhir --guide core --mappings ./examples/mappings --mapping patient_mapping --input ./examples/sample_patient.json
  kenya-fhir from-fhir --guide core --mappings ./examples/mappings --mapping patient_mapping --input fhir.json
  kenya-fhir validate --guide core --profile kenya-core-patient --input fhir.json
  kenya-fhir verify --suite ./examples/verify/hospital_suite.yaml --mappings ./examples/mappings
  kenya-fhir verify --route core.patient.to_fhir --db-dialect sqlite --db-dsn app.db --table patients --round-trip
  kenya-fhir structuremap --mappings ./examples/mappings --mapping patient_mapping
  kenya-fhir serve --addr 127.0.0.1:8080 --mappings ./examples/mappings --routes all
`
