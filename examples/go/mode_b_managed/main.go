// Command mode_b_managed demonstrates Mode B managed integration:
// loading CSV records via sources/generic, discovering source schemas,
// streaming/change-tracking records, composing a transaction Bundle, and
// submitting to an HIE/SHA endpoint with certification gating and PHI-safe auditing.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"

	"github.com/villefridus-ii-gitau/kenya-fhir/exchange"
	kenyafhir "github.com/villefridus-ii-gitau/kenya-fhir/sdk/go"
	"github.com/villefridus-ii-gitau/kenya-fhir/sources"
	"github.com/villefridus-ii-gitau/kenya-fhir/sources/generic"
)

func main() {
	ctx := context.Background()

	// 1. Load CSV records into the generic Mode B connector.
	csvFile, err := os.Open("./examples/data/patients.csv")
	if err != nil {
		log.Fatal(err)
	}
	defer csvFile.Close()

	conn := generic.NewConnector()
	if err := conn.LoadCSV("patients", csvFile); err != nil {
		log.Fatal(err)
	}

	// 2. Discover source schema dynamically before mapping.
	schemas, err := conn.DiscoverSchema(ctx)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("1. Discovered table %q with %d columns\n", schemas[0].Name, len(schemas[0].Columns))

	// 3. Spin up a local mock HIE/SHA FHIR endpoint.
	hieMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/fhir+json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"resourceType": "Bundle",
			"type":         "transaction-response",
		})
	}))
	defer hieMock.Close()

	// 4. Verify production exchange blocks without DHA certification attestation.
	prodClient := kenyafhir.NewExchangeClient(exchange.Config{
		BaseURL: hieMock.URL,
		Stage:   exchange.StageProduction,
	})
	if _, err := prodClient.SubmitBundle(ctx, map[string]any{"resourceType": "Bundle", "type": "transaction"}); errors.Is(err, exchange.ErrCertificationRequired) {
		fmt.Printf("2. Production stage blocked without certification: %v\n", err)
	}

	// 5. Configure Adapter with Sandbox ExchangeClient + Generic Connector.
	sandboxClient := kenyafhir.NewExchangeClient(exchange.Config{
		BaseURL:         hieMock.URL,
		Stage:           exchange.StageSandbox,
		FacilityMFLCode: "13080",
	})
	adapter, err := kenyafhir.NewAdapter(kenyafhir.Config{
		Guide:            kenyafhir.GuideCore,
		Version:          "1.0.0",
		MappingsDir:      "./examples/mappings",
		StrictValidation: true,
		SourceConnector:  conn,
		ExchangeClient:   sandboxClient,
	})
	if err != nil {
		log.Fatal(err)
	}

	// 6. Fetch & transform records from the connector, then compose & submit a Bundle.
	results, err := adapter.FetchAndTransform(ctx, "patient_mapping", "patients", sources.QueryOptions{Limit: 10})
	if err != nil {
		log.Fatal(err)
	}
	items := make([]kenyafhir.BundleItem, 0, len(results))
	for _, r := range results {
		items = append(items, kenyafhir.BundleItem{Resource: r.Resource})
	}
	bundle, valRes, err := adapter.ComposeBundle(kenyafhir.BundleOptions{
		Type:     "transaction",
		UseUUIDs: true,
	}, items)
	if err != nil || !valRes.Valid {
		log.Fatalf("ComposeBundle failed: err=%v issues=%+v", err, valRes.Issues)
	}

	resp, err := adapter.ExchangeBundle(ctx, bundle)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("3. Submitted %d patient(s) to Sandbox HIE -> HTTP %d (Idempotency-Key=%s)\n",
		len(results), resp.StatusCode, resp.IdempotencyKey)
	fmt.Printf("4. PHI-redacted audit digest: %s\n", resp.Audit.RedactedDigest)
}
