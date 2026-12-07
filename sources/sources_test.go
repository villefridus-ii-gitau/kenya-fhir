package sources_test

import (
	"context"
	stdsql "database/sql"
	"strconv"
	"strings"
	"testing"

	"github.com/villefridus-ii-gitau/kenya-fhir/sources"
	"github.com/villefridus-ii-gitau/kenya-fhir/sources/generic"
	"github.com/villefridus-ii-gitau/kenya-fhir/sources/nosql"
	sqlconn "github.com/villefridus-ii-gitau/kenya-fhir/sources/sql"
	_ "github.com/villefridus-ii-gitau/kenya-fhir/sources/sql/drivers"
)

type mockSQLExec struct {
	queries []string
	args    [][]any
	pages   map[int][]map[string]any
	callNum int
}

func (m *mockSQLExec) PingContext(context.Context) error { return nil }

func (m *mockSQLExec) QueryRows(_ context.Context, query string, args ...any) ([]map[string]any, error) {
	m.queries = append(m.queries, query)
	m.args = append(m.args, args)
	if strings.Contains(query, "information_schema.columns") || strings.Contains(query, "all_tab_columns") {
		return []map[string]any{
			{"table_name": "patients", "column_name": "patient_id", "data_type": "varchar", "is_nullable": "NO"},
			{"table_name": "patients", "column_name": "full_name", "data_type": "varchar", "is_nullable": "NO"},
		}, nil
	}
	if m.pages != nil {
		// Behave like a real executor: slice the flattened dataset by the
		// query's OFFSET/LIMIT clauses.
		var all []map[string]any
		for i := 0; ; i++ {
			page, ok := m.pages[i]
			if !ok {
				break
			}
			all = append(all, page...)
		}
		offset, limit := 0, 0
		if idx := strings.Index(query, "OFFSET "); idx >= 0 {
			rest := query[idx+len("OFFSET "):]
			if sp := strings.IndexByte(rest, ' '); sp >= 0 {
				rest = rest[:sp]
			}
			offset, _ = strconv.Atoi(rest)
		}
		if idx := strings.Index(query, "LIMIT "); idx >= 0 {
			rest := query[idx+len("LIMIT "):]
			if sp := strings.IndexByte(rest, ' '); sp >= 0 {
				rest = rest[:sp]
			}
			limit, _ = strconv.Atoi(rest)
		}
		if offset >= len(all) {
			return nil, nil
		}
		end := len(all)
		if limit > 0 && offset+limit < end {
			end = offset + limit
		}
		return all[offset:end], nil
	}
	return []map[string]any{
		{"id": "1", "patient_id": "P10023", "full_name": "Jane Wanjiku", "gender": "female", "birth_date": "1995-06-10", "updated_at": "2026-11-23T08:00:00Z"},
	}, nil
}

func (m *mockSQLExec) Close() error { return nil }

func TestGenericConnector(t *testing.T) {
	ctx := context.Background()
	gen := generic.NewConnector()
	if gen.Name() != "generic" {
		t.Fatalf("unexpected name %q", gen.Name())
	}

	// CSV + JSON array + JSON single object
	if err := gen.LoadCSV("patients", strings.NewReader("id,patient_id,full_name,gender,birth_date,updated_at\n1,P10023,Jane Wanjiku,female,1995-06-10,2026-11-23T08:00:00Z\n2,P10024,John Kamau,male,1988-01-05,2026-11-23T09:00:00Z\n")); err != nil {
		t.Fatal(err)
	}
	if err := gen.LoadJSON("visits", []byte(`[{"visit_id":"V1"},{"visit_id":"V2"}]`)); err != nil {
		t.Fatal(err)
	}
	if err := gen.LoadJSON("single", []byte(`{"id":"S1"}`)); err != nil {
		t.Fatal(err)
	}
	if err := gen.LoadJSON("bad", []byte(`{invalid`)); err == nil {
		t.Fatalf("expected error on invalid JSON")
	}

	schemas, err := gen.DiscoverSchema(ctx)
	if err != nil || len(schemas) != 3 {
		t.Fatalf("unexpected generic schemas: %+v err=%v", schemas, err)
	}
	recs, err := gen.FetchRecords(ctx, "patients", sources.QueryOptions{Limit: 1, Offset: 0, Filters: map[string]any{"gender": "female"}})
	if err != nil || len(recs) != 1 || recs[0]["patient_id"] != "P10023" {
		t.Fatalf("unexpected generic fetch: %+v err=%v", recs, err)
	}
	// Offset beyond length returns empty slice
	empty, err := gen.FetchRecords(ctx, "patients", sources.QueryOptions{Offset: 99})
	if err != nil || len(empty) != 0 {
		t.Fatalf("expected empty slice beyond offset, got %+v err=%v", empty, err)
	}

	// StreamRecords
	ch, errs := gen.StreamRecords(ctx, "patients", sources.QueryOptions{})
	var streamed int
	for range ch {
		streamed++
	}
	if err := <-errs; err != nil || streamed != 2 {
		t.Fatalf("expected 2 streamed records, got %d err=%v", streamed, err)
	}

	// TrackChanges filters by since watermark
	changes, err := gen.TrackChanges(ctx, "patients", "2026-11-23T08:30:00Z")
	if err != nil || len(changes) != 1 || changes[0].Record["patient_id"] != "P10024" {
		t.Fatalf("unexpected generic TrackChanges: %+v err=%v", changes, err)
	}
}

func TestInMemoryPageBoundariesAndOwnership(t *testing.T) {
	ctx := context.Background()
	row := map[string]any{"id": "1", "name": []any{"synthetic"}}
	g := generic.NewConnector()
	g.AddRecords("sample", row)
	m := nosql.NewMemoryDocumentStore()
	m.Insert("sample", row)
	row["name"].([]any)[0] = "changed"
	for _, c := range []sources.Connector{g, nosql.NewConnector("", m)} {
		if _, err := c.FetchRecords(ctx, "sample", sources.QueryOptions{Offset: -1}); err == nil {
			t.Fatalf("%s accepted negative offset", c.Name())
		}
		if _, err := c.FetchRecords(ctx, "sample", sources.QueryOptions{Offset: 1, Limit: int(^uint(0) >> 1)}); err != nil {
			t.Fatal(err)
		}
		rows, err := c.FetchRecords(ctx, "sample", sources.QueryOptions{Limit: 1})
		if err != nil || len(rows) != 1 || rows[0]["name"].([]any)[0] != "synthetic" {
			t.Fatalf("invalid page: %v %v", rows, err)
		}
		rows[0]["name"].([]any)[0] = "returned"
		rows, err = c.FetchRecords(ctx, "sample", sources.QueryOptions{Limit: 1})
		if err != nil || rows[0]["name"].([]any)[0] != "synthetic" {
			t.Fatal("store shares returned records")
		}
	}
}

func TestSQLConnectorDialectsStreamingAndSafety(t *testing.T) {
	ctx := context.Background()

	dialects := []struct {
		dialect   sqlconn.Dialect
		wantQuote string
		wantPlace string
	}{
		{sqlconn.DialectPostgres, `"patients"`, "$1"},
		{sqlconn.DialectMySQL, "`patients`", "?"},
		{sqlconn.DialectSQLite, `"patients"`, "?"},
		{sqlconn.DialectSQLServer, "[patients]", "@p1"},
		{sqlconn.DialectOracle, `"patients"`, ":1"},
	}

	for _, tc := range dialects {
		exec := &mockSQLExec{}
		conn := sqlconn.NewConnector(tc.dialect, "public", exec)
		if err := conn.Connect(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.FetchRecords(ctx, "patients", sources.QueryOptions{
			Filters: map[string]any{"gender": "female"},
			OrderBy: "patient_id",
			Limit:   5,
			Offset:  1,
		}); err != nil {
			t.Fatalf("dialect %s FetchRecords failed: %v", tc.dialect, err)
		}
		lastQ := exec.queries[len(exec.queries)-1]
		if !strings.Contains(lastQ, tc.wantQuote) || !strings.Contains(lastQ, tc.wantPlace) {
			t.Fatalf("dialect %s query %q missing %q or %q", tc.dialect, lastQ, tc.wantQuote, tc.wantPlace)
		}
	}

	// SQL injection attempt on table/column/orderBy is rejected
	exec := &mockSQLExec{}
	pg := sqlconn.NewConnector(sqlconn.DialectPostgres, "public", exec)
	if _, err := pg.FetchRecords(ctx, "patients; DROP TABLE users", sources.QueryOptions{}); err == nil {
		t.Fatalf("expected unsafe table name to be rejected")
	}
	if _, err := pg.FetchRecords(ctx, "patients", sources.QueryOptions{Filters: map[string]any{"bad col": "x"}}); err == nil {
		t.Fatalf("expected unsafe filter column to be rejected")
	}
	if _, err := pg.FetchRecords(ctx, "patients", sources.QueryOptions{OrderBy: "1; DROP"}); err == nil {
		t.Fatalf("expected unsafe order_by to be rejected")
	}

	// Schema discovery + TrackChanges
	sqlSchemas, err := pg.DiscoverSchema(ctx)
	if err != nil || len(sqlSchemas) != 1 || sqlSchemas[0].Name != "patients" {
		t.Fatalf("unexpected SQL schema: %+v err=%v", sqlSchemas, err)
	}
	events, err := pg.TrackChanges(ctx, "patients", "2026-11-22T00:00:00Z")
	if err != nil || len(events) != 1 || events[0].RecordID != "1" {
		t.Fatalf("unexpected SQL TrackChanges: %+v err=%v", events, err)
	}

	// Multi-page StreamRecords: Limit is a total cap (consistent with
	// FetchRecords and the database/sql path), checked both capped and
	// unlimited across pages.
	countRows := func(opts sources.QueryOptions) (int, error) {
		// The mock pages by call number, so give each stream a fresh mock.
		pagedExec := &mockSQLExec{
			pages: map[int][]map[string]any{
				0: {{"id": "1"}, {"id": "2"}},
				1: {{"id": "3"}},
			},
		}
		pagedConn := sqlconn.NewConnector(sqlconn.DialectPostgres, "public", pagedExec)
		ch, errs := pagedConn.StreamRecords(ctx, "patients", opts)
		n := 0
		for range ch {
			n++
		}
		return n, <-errs
	}
	if count, err := countRows(sources.QueryOptions{Limit: 2}); err != nil || count != 2 {
		t.Fatalf("capped stream: got %d rows err=%v, want 2 (Limit is a cap)", count, err)
	}
	if count, err := countRows(sources.QueryOptions{}); err != nil || count != 3 {
		t.Fatalf("unlimited stream: got %d rows err=%v, want 3 across pages", count, err)
	}
}

func TestNoSQLConnector(t *testing.T) {
	ctx := context.Background()
	mem := nosql.NewMemoryDocumentStore()
	mem.Insert("patients",
		map[string]any{"_id": "P10023", "full_name": "Jane Wanjiku", "gender": "female", "updated_at": "2026-11-23T08:00:00Z"},
		map[string]any{"_id": "P10024", "full_name": "John Kamau", "gender": "male", "updated_at": "2026-11-23T07:00:00Z"},
	)
	mongo := nosql.NewConnector("mongodb", mem)
	if mongo.Name() != "nosql:mongodb" {
		t.Fatalf("unexpected connector name: %s", mongo.Name())
	}
	if err := mongo.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	schemas, err := mongo.DiscoverSchema(ctx)
	if err != nil || len(schemas) != 1 || schemas[0].Name != "patients" {
		t.Fatalf("unexpected NoSQL schemas: %+v err=%v", schemas, err)
	}
	docs, err := mongo.FetchRecords(ctx, "patients", sources.QueryOptions{Filters: map[string]any{"gender": "female"}, Limit: 5})
	if err != nil || len(docs) != 1 || docs[0]["_id"] != "P10023" {
		t.Fatalf("unexpected NoSQL docs: %+v err=%v", docs, err)
	}
	ch, errs := mongo.StreamRecords(ctx, "patients", sources.QueryOptions{})
	n := 0
	for range ch {
		n++
	}
	if err := <-errs; err != nil || n != 2 {
		t.Fatalf("expected 2 streamed NoSQL docs, got %d err=%v", n, err)
	}
	events, err := mongo.TrackChanges(ctx, "patients", "2026-11-23T07:30:00Z")
	if err != nil || len(events) != 1 || events[0].RecordID != "P10023" {
		t.Fatalf("unexpected NoSQL changes: %+v err=%v", events, err)
	}
}

func TestRealSQLiteEndToEnd(t *testing.T) {
	ctx := context.Background()
	dbPath := t.TempDir() + "/test.db"

	db, err := stdsql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("stdsql.Open sqlite failed: %v", err)
	}
	_, err = db.Exec(`
		CREATE TABLE patients (
			id TEXT PRIMARY KEY,
			patient_id TEXT NOT NULL,
			full_name TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);
		INSERT INTO patients (id, patient_id, full_name, updated_at) VALUES
			('1', 'P10023', 'Jane Wanjiku', '2026-11-23T08:00:00Z'),
			('2', 'P10024', 'John Kamau', '2026-11-23T09:00:00Z');
	`)
	_ = db.Close()
	if err != nil {
		t.Fatal(err)
	}

	conn, err := sqlconn.Open(sqlconn.DialectSQLite, dbPath, "")
	if err != nil {
		t.Fatalf("sqlconn.Open sqlite failed: %v", err)
	}
	defer conn.Close()

	schemas, err := conn.DiscoverSchema(ctx)
	if err != nil || len(schemas) != 1 || schemas[0].Name != "patients" || len(schemas[0].Columns) != 4 {
		t.Fatalf("unexpected SQLite schema: %+v err=%v", schemas, err)
	}
	rows, err := conn.FetchRecords(ctx, "patients", sources.QueryOptions{
		Filters: map[string]any{"patient_id": "P10023"},
		OrderBy: "id",
	})
	if err != nil || len(rows) != 1 || rows[0]["full_name"] != "Jane Wanjiku" {
		t.Fatalf("unexpected SQLite FetchRecords: %+v err=%v", rows, err)
	}
	ch, errs := conn.StreamRecords(ctx, "patients", sources.QueryOptions{Limit: 1, OrderBy: "id"})
	streamed := 0
	for range ch {
		streamed++
	}
	if err := <-errs; err != nil || streamed != 1 {
		t.Fatalf("expected 1 streamed SQLite row (Limit: 1), got %d err=%v", streamed, err)
	}
	events, err := conn.TrackChanges(ctx, "patients", "2026-11-23T08:30:00Z")
	if err != nil || len(events) != 1 || events[0].RecordID != "2" {
		t.Fatalf("unexpected SQLite TrackChanges: %+v err=%v", events, err)
	}
}

func TestSQLiteSelectedSchema(t *testing.T) {
	db, err := stdsql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1) // Attached databases belong to the connection.
	_, err = db.Exec(`
		ATTACH DATABASE ':memory:' AS "clinic-west";
		CREATE TABLE main.patients (id TEXT, updated_at TEXT);
		CREATE TABLE main.unrelated (id TEXT);
		CREATE TABLE "clinic-west".patients (id TEXT, updated_at TEXT, clinic_field TEXT);
		INSERT INTO main.patients VALUES ('main', '2026-01-01');
		INSERT INTO "clinic-west".patients VALUES ('clinic', '2026-01-01', 'sample');`)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	conn := sqlconn.NewFromStdDB(sqlconn.DialectSQLite, "clinic-west", db)
	schema, err := conn.DiscoverSchema(ctx)
	if err != nil || len(schema) != 1 || schema[0].Name != "patients" || len(schema[0].Columns) != 3 {
		t.Fatalf("selected database schema = %+v, err = %v", schema, err)
	}
	rows, err := conn.FetchRecords(ctx, "patients", sources.QueryOptions{})
	if err != nil || len(rows) != 1 || rows[0]["id"] != "clinic" {
		t.Fatalf("selected database rows = %+v, err = %v", rows, err)
	}
	events, err := conn.TrackChanges(ctx, "patients", "")
	if err != nil || len(events) != 1 || events[0].RecordID != "clinic" {
		t.Fatalf("selected database changes = %+v, err = %v", events, err)
	}
}

func TestDiscoveryScopesToConnectionSchema(t *testing.T) {
	for dialect, scope := range map[sqlconn.Dialect]string{
		sqlconn.DialectMySQL:     "table_schema = DATABASE()",
		sqlconn.DialectSQLServer: "table_schema = SCHEMA_NAME()",
		sqlconn.DialectOracle:    "owner = SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA')",
	} {
		exec := &mockSQLExec{}
		conn := sqlconn.NewConnector(dialect, "", exec)
		schema, err := conn.DiscoverSchema(context.Background())
		if err != nil || len(schema) != 1 || len(exec.queries) != 1 || !strings.Contains(exec.queries[0], scope) {
			t.Errorf("schema discovery in %s: schema=%v query=%v err=%v", dialect, schema, exec.queries, err)
		}
	}
}
