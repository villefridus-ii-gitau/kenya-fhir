// Command kenya-fhir provides a CLI for inspecting Kenya DHA Implementation Guides,
// auditing official FHIR NPM packages, listing/importing predefined HTTP routes,
// transforming application records to and from FHIR R4, validating resources/Bundles,
// verifying database-backed API expectations, exporting StructureMaps, and serving
// the REST API and Studio UI.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/kenya-fhir/kenya-fhir/api"
	"github.com/kenya-fhir/kenya-fhir/engine"
	"github.com/kenya-fhir/kenya-fhir/profiles"
	"github.com/kenya-fhir/kenya-fhir/routes"
	_ "github.com/kenya-fhir/kenya-fhir/sources/sql/drivers"
	"github.com/kenya-fhir/kenya-fhir/verify"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	cmd := os.Args[1]
	switch cmd {
	case "guides":
		reg := profiles.NewRegistry()
		out, _ := json.MarshalIndent(reg.ListGuides(), "", "  ")
		fmt.Println(string(out))

	case "profiles":
		fs := flag.NewFlagSet("profiles", flag.ExitOnError)
		guide := fs.String("guide", "core", "DHA guide module (core, eclaims, kps, erx, ems, nccp)")
		_ = fs.Parse(os.Args[2:])
		reg := profiles.NewRegistry()
		out, _ := json.MarshalIndent(reg.ListProfiles(profiles.GuideID(*guide)), "", "  ")
		fmt.Println(string(out))

	case "routes":
		fs := flag.NewFlagSet("routes", flag.ExitOnError)
		packName := fs.String("pack", "all", "Predefined route pack (all, core, eclaims, kps, erx, ems, nccp)")
		routesFile := fs.String("routes-file", "", "Optional custom YAML/JSON route pack file")
		_ = fs.Parse(os.Args[2:])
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
		fs := flag.NewFlagSet("audit-package", flag.ExitOnError)
		guide := fs.String("guide", "core", "DHA guide module")
		online := fs.Bool("online", false, "Fetch live package.tgz from fhir.dha.go.ke")
		cacheDir := fs.String("cache", ".dha-cache", "Local package cache directory")
		_ = fs.Parse(os.Args[2:])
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
		fs := flag.NewFlagSet("to-fhir", flag.ExitOnError)
		guide := fs.String("guide", "core", "DHA guide module")
		version := fs.String("version", "", "Guide version")
		mappingsDir := fs.String("mappings", "./examples/mappings", "Mappings directory")
		mappingName := fs.String("mapping", "", "Mapping name")
		inputPath := fs.String("input", "", "Input JSON record file")
		_ = fs.Parse(os.Args[2:])
		if *mappingName == "" || *inputPath == "" {
			must(fmt.Errorf("--mapping and --input are required"))
		}
		adapter, err := engine.NewAdapter(engine.Config{
			Guide:       profiles.GuideID(*guide),
			Version:     *version,
			MappingsDir: *mappingsDir,
		})
		must(err)
		raw, err := os.ReadFile(*inputPath)
		must(err)
		var rec map[string]any
		must(json.Unmarshal(raw, &rec))
		res, err := adapter.ToFHIR(*mappingName, rec)
		must(err)
		out, _ := json.MarshalIndent(res, "", "  ")
		fmt.Println(string(out))

	case "from-fhir":
		fs := flag.NewFlagSet("from-fhir", flag.ExitOnError)
		guide := fs.String("guide", "core", "DHA guide module")
		mappingsDir := fs.String("mappings", "./examples/mappings", "Mappings directory")
		mappingName := fs.String("mapping", "", "Mapping name")
		inputPath := fs.String("input", "", "Input FHIR JSON file")
		_ = fs.Parse(os.Args[2:])
		if *mappingName == "" || *inputPath == "" {
			must(fmt.Errorf("--mapping and --input are required"))
		}
		adapter, err := engine.NewAdapter(engine.Config{
			Guide:       profiles.GuideID(*guide),
			MappingsDir: *mappingsDir,
		})
		must(err)
		raw, err := os.ReadFile(*inputPath)
		must(err)
		outMap, err := adapter.FromFHIR(*mappingName, raw)
		must(err)
		out, _ := json.MarshalIndent(outMap, "", "  ")
		fmt.Println(string(out))

	case "validate":
		fs := flag.NewFlagSet("validate", flag.ExitOnError)
		guide := fs.String("guide", "core", "DHA guide module")
		version := fs.String("version", "", "Guide version")
		profile := fs.String("profile", "", "Target profile ID or canonical URL")
		inputPath := fs.String("input", "", "Input FHIR JSON file")
		_ = fs.Parse(os.Args[2:])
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
		must(json.Unmarshal(raw, &resMap))
		valRes := adapter.Validate(resMap, *profile)
		out, _ := json.MarshalIndent(valRes, "", "  ")
		fmt.Println(string(out))
		if !valRes.Valid {
			os.Exit(2)
		}

	case "verify":
		fs := flag.NewFlagSet("verify", flag.ExitOnError)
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
		_ = fs.Parse(os.Args[2:])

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
			BaseURL: *baseURL,
			Handler: srv,
			Adapter: adapter,
			Routes:  srv.AllRoutes(),
		})

		var suite *verify.VerifySuite
		if *suitePath != "" {
			suite, err = verify.LoadSuiteFile(*suitePath)
			must(err)
		} else if *routeID != "" {
			valid := true
			tbl := *table
			if tbl == "" && *dataFile != "" {
				base := strings.TrimSuffix(*dataFile, ".csv")
				base = strings.TrimSuffix(base, ".json")
				if idx := strings.LastIndex(base, "/"); idx >= 0 {
					base = base[idx+1:]
				}
				tbl = base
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

		if *dbDialect != "" || *dbDSN != "" || *dataFile != "" {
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
		fs := flag.NewFlagSet("structuremap", flag.ExitOnError)
		mappingsDir := fs.String("mappings", "./examples/mappings", "Mappings directory")
		mappingName := fs.String("mapping", "", "Mapping name")
		_ = fs.Parse(os.Args[2:])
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
		fs := flag.NewFlagSet("serve", flag.ExitOnError)
		addr := fs.String("addr", ":8080", "HTTP listen address")
		mappingsDir := fs.String("mappings", "./examples/mappings", "Mappings directory")
		guide := fs.String("guide", "core", "Default DHA guide module")
		routesOpt := fs.String("routes", "all", "Predefined route packs to import (comma-separated, 'all', or 'none')")
		routesFile := fs.String("routes-file", "", "Optional custom YAML/JSON route pack file")
		_ = fs.Parse(os.Args[2:])
		adapter, err := engine.NewAdapter(engine.Config{
			Guide:       profiles.GuideID(*guide),
			MappingsDir: *mappingsDir,
		})
		must(err)
		srv := api.NewServer(adapter)
		for _, p := range strings.Split(*routesOpt, ",") {
			must(srv.ImportPredefinedRoutes(p))
		}
		if *routesFile != "" {
			must(srv.ImportRoutesFile(*routesFile))
		}
		fmt.Printf("kenya-fhir studio & API listening on http://localhost%s (%d predefined routes imported)\n",
			*addr, len(srv.ImportedRoutes()))
		must(http.ListenAndServe(*addr, srv))

	default:
		printUsage()
		os.Exit(1)
	}
}

func must(err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`kenya-fhir — Kenya Digital Health Agency (DHA) FHIR R4 Integration CLI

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
  kenya-fhir serve --addr :8080 --mappings ./examples/mappings --routes all`)
}
