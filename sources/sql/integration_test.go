package sql

import (
	"context"
	stdsql "database/sql"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/villefridus-ii-gitau/kenya-fhir/sources"
	_ "github.com/villefridus-ii-gitau/kenya-fhir/sources/sql/drivers"
)

// Live-database integration tests, gated on DSN env vars so the normal
// suite stays hermetic:
//
//	KENYA_FHIR_TEST_POSTGRES_DSN=postgres://user:pass@host/db?sslmode=disable
//	KENYA_FHIR_TEST_MYSQL_DSN=user:pass@tcp(host:3306)/db
//
// CI runs these nightly against service containers (see nightly.yml).

func TestSQLIntegrationPostgres(t *testing.T) {
	runSQLIntegration(t, DialectPostgres, "postgres", "KENYA_FHIR_TEST_POSTGRES_DSN")
}

func TestSQLIntegrationMySQL(t *testing.T) {
	runSQLIntegration(t, DialectMySQL, "mysql", "KENYA_FHIR_TEST_MYSQL_DSN")
}

func runSQLIntegration(t *testing.T, dialect Dialect, driverName, envVar string) {
	t.Helper()
	dsn := os.Getenv(envVar)
	if dsn == "" {
		t.Skipf("skipping live %s integration test: %s not set", dialect, envVar)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	db, err := stdsql.Open(driverName, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS kenya_fhir_it`); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE kenya_fhir_it (id VARCHAR(64) PRIMARY KEY, name VARCHAR(128), updated_at VARCHAR(64))`); err != nil {
		t.Fatalf("create table: %v", err)
	}
	defer func() {
		_, _ = db.ExecContext(context.Background(), `DROP TABLE IF EXISTS kenya_fhir_it`)
	}()
	insert := `INSERT INTO kenya_fhir_it (id, name, updated_at) VALUES (?, ?, ?)`
	if dialect == DialectPostgres {
		insert = `INSERT INTO kenya_fhir_it (id, name, updated_at) VALUES ($1, $2, $3)`
	}
	for _, row := range []struct{ id, name, updated string }{
		{"2", "bravo", "2026-01-02T00:00:00Z"},
		{"1", "alpha", "2026-01-01T00:00:00Z"},
		{"3", "charlie", "2026-01-03T00:00:00Z"},
	} {
		if _, err := db.ExecContext(ctx, insert, row.id, row.name, row.updated); err != nil {
			t.Fatalf("insert %s: %v", row.id, err)
		}
	}

	conn, err := OpenContext(ctx, dialect, dsn, "")
	if err != nil {
		t.Fatalf("open connector: %v", err)
	}
	defer conn.Close()

	schemas, err := conn.DiscoverSchema(ctx)
	if err != nil {
		t.Fatalf("discover schema: %v", err)
	}
	found := false
	for _, s := range schemas {
		if s.Name == "kenya_fhir_it" && len(s.Columns) == 3 {
			found = true
		}
	}
	if !found {
		t.Fatalf("discovered schemas missing kenya_fhir_it with 3 columns: %+v", schemas)
	}

	rows, err := conn.FetchRecords(ctx, "kenya_fhir_it", sources.QueryOptions{
		Filters: map[string]any{"name": "bravo"},
	})
	if err != nil || len(rows) != 1 || fmt.Sprint(rows[0]["id"]) != "2" {
		t.Fatalf("filtered fetch: rows=%v err=%v", rows, err)
	}

	rows, err = conn.FetchRecords(ctx, "kenya_fhir_it", sources.QueryOptions{OrderBy: "id DESC", Limit: 2})
	if err != nil || len(rows) != 2 || fmt.Sprint(rows[0]["id"]) != "3" || fmt.Sprint(rows[1]["id"]) != "2" {
		t.Fatalf("ordered/limited fetch: rows=%v err=%v", rows, err)
	}

	count := 0
	out, errs := conn.StreamRecords(ctx, "kenya_fhir_it", sources.QueryOptions{})
	for range out {
		count++
	}
	if err := <-errs; err != nil {
		t.Fatalf("stream: %v", err)
	}
	if count != 3 {
		t.Fatalf("streamed %d rows, want 3", count)
	}

	events, err := conn.TrackChanges(ctx, "kenya_fhir_it", "2026-01-01T12:00:00Z")
	if err != nil || len(events) != 2 {
		t.Fatalf("track changes: events=%v err=%v, want the 2 rows newer than the watermark", events, err)
	}
}
