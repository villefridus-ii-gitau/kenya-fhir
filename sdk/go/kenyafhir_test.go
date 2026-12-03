package kenyafhir_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/villefridus-ii-gitau/kenya-fhir/exchange"
	kenyafhir "github.com/villefridus-ii-gitau/kenya-fhir/sdk/go"
	"github.com/villefridus-ii-gitau/kenya-fhir/sources/generic"
	"github.com/villefridus-ii-gitau/kenya-fhir/verify"
)

func TestGoSDKFacade(t *testing.T) {
	conn := generic.NewConnector()
	conn.AddRecords("patients", map[string]any{
		"patient_id": "P10023",
		"full_name":  "Jane Wanjiku",
		"birth_date": "1995-06-10",
		"gender":     "female",
	})

	cfg := kenyafhir.WithSource(kenyafhir.Config{
		Guide:            kenyafhir.GuideCore,
		Version:          "1.0.0",
		StrictValidation: true,
	}, conn)

	adapter, err := kenyafhir.NewAdapter(cfg)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := adapter.RegisterMapping([]byte(`
name: sdk_patient
guide: core
resource: Patient
profile: kenya-core-patient
id_field: patient_id
fields:
  patient_id:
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
`)); err != nil {
		t.Fatal(err)
	}

	res, err := adapter.ToFHIR("sdk_patient", map[string]any{
		"patient_id": "P10023",
		"full_name":  "Jane Wanjiku",
		"birth_date": "1995-06-10",
		"gender":     "female",
	})
	if err != nil || !res.Validation.Valid {
		t.Fatalf("SDK ToFHIR failed: err=%v res=%+v", err, res)
	}

	client := kenyafhir.NewExchangeClient(exchange.Config{Stage: exchange.StageSandbox})
	if client == nil {
		t.Fatalf("expected non-nil ExchangeClient")
	}

	if _, err := conn.FetchRecords(context.Background(), "patients", struct {
		Limit   int            `json:"limit,omitempty"`
		Offset  int            `json:"offset,omitempty"`
		Filters map[string]any `json:"filters,omitempty"`
		OrderBy string         `json:"order_by,omitempty"`
	}{}); err != nil {
		t.Fatalf("connector sanity fetch failed: %v", err)
	}

	// Test MountRoutes, PredefinedRoutePack, and NewVerifier
	pack, err := kenyafhir.PredefinedRoutePack("core")
	if err != nil || len(pack.Routes) == 0 {
		t.Fatalf("PredefinedRoutePack failed: err=%v", err)
	}
	mux := http.NewServeMux()
	srv, err := kenyafhir.MountRoutes(mux, adapter, kenyafhir.MountOptions{
		Prefix:           "/fhir",
		PredefinedGuides: []string{"core"},
	})
	if err != nil {
		t.Fatalf("MountRoutes failed: %v", err)
	}
	ts := httptest.NewServer(mux)
	defer ts.Close()

	// MountRoutes uses patient_mapping; ensure sdk_patient or patient_mapping exists for core.patient.to_fhir
	_, _ = adapter.RegisterMapping([]byte(`
name: patient_mapping
guide: core
resource: Patient
profile: kenya-core-patient
id_field: patient_id
fields:
  patient_id:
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
	verifier := kenyafhir.NewVerifier(verify.Options{
		BaseURL:   ts.URL + "/fhir",
		Adapter:   adapter,
		Connector: conn,
		Routes:    srv.AllRoutes(),
	})
	rep, err := verifier.RunQuick(context.Background(), verify.QuickOptions{
		RouteID: "core.patient.to_fhir",
		Table:   "patients",
	})
	if err != nil || !rep.Passed {
		t.Fatalf("NewVerifier RunQuick failed: err=%v rep=%s", err, rep.FormatText())
	}
}
