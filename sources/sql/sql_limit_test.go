package sql

import (
	"context"
	stdsql "database/sql"
	"errors"
	"testing"

	"github.com/villefridus-ii-gitau/kenya-fhir/sources"
	_ "github.com/villefridus-ii-gitau/kenya-fhir/sources/sql/drivers"
)

func TestOpenContextRejectsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	conn, err := OpenContext(ctx, DialectSQLite, ":memory:", "")
	if conn != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context cancellation, got connector %v, error %v", conn, err)
	}
}

func TestStreamRecordsRespectsLimit(t *testing.T) {
	db, err := stdsql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`CREATE TABLE patients (id TEXT, name TEXT); INSERT INTO patients VALUES ('1','a'),('2','b'),('3','c'),('4','d');`); err != nil {
		t.Fatal(err)
	}
	connector := NewFromStdDB(DialectSQLite, "", db)
	rows, errs := connector.StreamRecords(context.Background(), "patients", sources.QueryOptions{Limit: 2})
	count := 0
	for range rows {
		count++
	}
	if err := <-errs; err != nil {
		t.Fatalf("stream error: %v", err)
	}
	if count != 2 {
		t.Fatalf("expected 2 streamed rows, got %d", count)
	}
}
