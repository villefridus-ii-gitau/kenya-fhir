// Package sql provides a dialect-aware SQL implementation of sources.Connector
// supporting PostgreSQL, MySQL/MariaDB, SQLite, SQL Server, and Oracle via
// database/sql or a custom QueryExecutor.
package sql

import (
	"context"
	stdsql "database/sql"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/kenya-fhir/kenya-fhir/sources"
)

// Dialect specifies SQL placeholder and identifier quoting conventions.
type Dialect string

const (
	DialectPostgres  Dialect = "postgres"
	DialectMySQL     Dialect = "mysql"
	DialectSQLite    Dialect = "sqlite"
	DialectSQLServer Dialect = "sqlserver"
	DialectOracle    Dialect = "oracle"
)

// QueryExecutor abstracts *sql.DB so callers can inject standard database/sql or mocks without heavy driver bloat.
type QueryExecutor interface {
	PingContext(ctx context.Context) error
	QueryRows(ctx context.Context, query string, args ...any) ([]map[string]any, error)
	Close() error
}

// DBExecutor wraps a standard *database/sql.DB to satisfy QueryExecutor.
type DBExecutor struct {
	DB *stdsql.DB
}

func (d *DBExecutor) PingContext(ctx context.Context) error {
	return d.DB.PingContext(ctx)
}

func (d *DBExecutor) QueryRows(ctx context.Context, query string, args ...any) ([]map[string]any, error) {
	rows, err := d.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}

	var result []map[string]any
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		row := make(map[string]any, len(cols))
		for i, col := range cols {
			if b, ok := vals[i].([]byte); ok {
				row[col] = string(b)
			} else {
				row[col] = vals[i]
			}
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func (d *DBExecutor) Close() error {
	return d.DB.Close()
}

// Connector implements sources.Connector over PostgreSQL, MySQL, MariaDB, SQLite, SQL Server, or Oracle.
type Connector struct {
	dialect         Dialect
	schemaName      string
	watermarkColumn string
	exec            QueryExecutor
}

// NewConnector creates a SQL Connector with the given dialect and QueryExecutor.
func NewConnector(dialect Dialect, schemaName string, exec QueryExecutor) *Connector {
	if schemaName == "" && dialect == DialectPostgres {
		schemaName = "public"
	}
	return &Connector{
		dialect:         dialect,
		schemaName:      schemaName,
		watermarkColumn: "updated_at",
		exec:            exec,
	}
}

// NewFromStdDB wraps a standard *database/sql.DB.
func NewFromStdDB(dialect Dialect, schemaName string, db *stdsql.DB) *Connector {
	return NewConnector(dialect, schemaName, &DBExecutor{DB: db})
}

// Open opens a database/sql connection for the given dialect and DSN and verifies
// connectivity with PingContext. Callers must register the matching SQL driver
// (for example by blank-importing github.com/kenya-fhir/kenya-fhir/sources/sql/drivers).
func Open(dialect Dialect, dsn, schemaName string) (*Connector, error) {
	var driverName string
	switch dialect {
	case DialectPostgres:
		driverName = "postgres"
	case DialectMySQL:
		driverName = "mysql"
	case DialectSQLite:
		driverName = "sqlite"
	default:
		return nil, fmt.Errorf("direct Open not built-in for dialect %q; pass *sql.DB to NewFromStdDB", dialect)
	}
	db, err := stdsql.Open(driverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("opening %s database (ensure sources/sql/drivers is imported): %w", dialect, err)
	}
	conn := NewFromStdDB(dialect, schemaName, db)
	if err := conn.Connect(context.Background()); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("connecting to %s database: %w", dialect, err)
	}
	return conn, nil
}

func (c *Connector) Name() string { return "sql:" + string(c.dialect) }

func (c *Connector) Connect(ctx context.Context) error {
	if c.exec == nil {
		return fmt.Errorf("sql connector has nil QueryExecutor")
	}
	return c.exec.PingContext(ctx)
}

var safeIdent = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func validateIdent(id string) error {
	if !safeIdent.MatchString(id) {
		return fmt.Errorf("unsafe SQL identifier %q", id)
	}
	return nil
}

func (c *Connector) quoteIdent(id string) string {
	switch c.dialect {
	case DialectMySQL:
		return "`" + id + "`"
	case DialectSQLServer:
		return "[" + id + "]"
	default:
		return `"` + id + `"`
	}
}

func (c *Connector) placeholder(idx int) string {
	switch c.dialect {
	case DialectPostgres:
		return fmt.Sprintf("$%d", idx)
	case DialectSQLServer:
		return fmt.Sprintf("@p%d", idx)
	case DialectOracle:
		return fmt.Sprintf(":%d", idx)
	default:
		return "?"
	}
}

func (c *Connector) DiscoverSchema(ctx context.Context) ([]sources.TableSchema, error) {
	if c.dialect == DialectSQLite {
		return c.discoverSQLiteSchema(ctx)
	}
	query := "SELECT table_name, column_name, data_type, is_nullable FROM information_schema.columns"
	var args []any
	if c.schemaName != "" {
		query += " WHERE table_schema = " + c.placeholder(1)
		args = append(args, c.schemaName)
	}
	query += " ORDER BY table_name, ordinal_position"

	rows, err := c.exec.QueryRows(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("discovering SQL schema: %w", err)
	}

	byTable := make(map[string][]sources.ColumnSchema)
	for _, r := range rows {
		tbl := fmt.Sprint(r["table_name"])
		col := fmt.Sprint(r["column_name"])
		dt := fmt.Sprint(r["data_type"])
		nullable := strings.EqualFold(fmt.Sprint(r["is_nullable"]), "YES")
		byTable[tbl] = append(byTable[tbl], sources.ColumnSchema{
			Name:     col,
			DataType: dt,
			Nullable: nullable,
		})
	}

	var tables []sources.TableSchema
	for name, cols := range byTable {
		tables = append(tables, sources.TableSchema{Name: name, Columns: cols})
	}
	sort.Slice(tables, func(i, j int) bool { return tables[i].Name < tables[j].Name })
	return tables, nil
}

func (c *Connector) discoverSQLiteSchema(ctx context.Context) ([]sources.TableSchema, error) {
	tblRows, err := c.exec.QueryRows(ctx, "SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name")
	if err != nil {
		return nil, fmt.Errorf("discovering SQLite tables: %w", err)
	}
	tables := make([]sources.TableSchema, 0, len(tblRows))
	for _, tr := range tblRows {
		tbl := fmt.Sprint(tr["name"])
		if err := validateIdent(tbl); err != nil {
			return nil, err
		}
		pragmaRows, err := c.exec.QueryRows(ctx, fmt.Sprintf("PRAGMA table_info(%s)", c.quoteIdent(tbl)))
		if err != nil {
			return nil, fmt.Errorf("inspecting SQLite table %q: %w", tbl, err)
		}
		cols := make([]sources.ColumnSchema, 0, len(pragmaRows))
		for _, pr := range pragmaRows {
			notNull := fmt.Sprint(pr["notnull"]) == "1"
			isPK := fmt.Sprint(pr["pk"]) != "0" && fmt.Sprint(pr["pk"]) != "<nil>"
			cols = append(cols, sources.ColumnSchema{
				Name:     fmt.Sprint(pr["name"]),
				DataType: fmt.Sprint(pr["type"]),
				Nullable: !notNull,
				IsKey:    isPK,
			})
		}
		tables = append(tables, sources.TableSchema{Name: tbl, Columns: cols})
	}
	return tables, nil
}

func (c *Connector) FetchRecords(ctx context.Context, table string, opts sources.QueryOptions) ([]map[string]any, error) {
	if err := validateIdent(table); err != nil {
		return nil, err
	}
	var sb strings.Builder
	sb.WriteString("SELECT * FROM ")
	sb.WriteString(c.quoteIdent(table))

	var args []any
	argIdx := 1
	if len(opts.Filters) > 0 {
		keys := make([]string, 0, len(opts.Filters))
		for k := range opts.Filters {
			if err := validateIdent(k); err != nil {
				return nil, err
			}
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var conds []string
		for _, k := range keys {
			conds = append(conds, fmt.Sprintf("%s = %s", c.quoteIdent(k), c.placeholder(argIdx)))
			args = append(args, opts.Filters[k])
			argIdx++
		}
		sb.WriteString(" WHERE ")
		sb.WriteString(strings.Join(conds, " AND "))
	}

	if opts.OrderBy != "" {
		if err := validateIdent(opts.OrderBy); err != nil {
			return nil, err
		}
		sb.WriteString(" ORDER BY ")
		sb.WriteString(c.quoteIdent(opts.OrderBy))
	}
	if opts.Limit > 0 {
		sb.WriteString(fmt.Sprintf(" LIMIT %d", opts.Limit))
	}
	if opts.Offset > 0 {
		sb.WriteString(fmt.Sprintf(" OFFSET %d", opts.Offset))
	}

	return c.exec.QueryRows(ctx, sb.String(), args...)
}

func (c *Connector) StreamRecords(ctx context.Context, table string, opts sources.QueryOptions) (<-chan map[string]any, <-chan error) {
	out := make(chan map[string]any)
	errs := make(chan error, 1)
	go func() {
		defer close(out)
		defer close(errs)
		pageSize := opts.Limit
		if pageSize <= 0 {
			pageSize = 100
		}
		offset := opts.Offset
		for {
			pageOpts := opts
			pageOpts.Limit = pageSize
			pageOpts.Offset = offset
			rows, err := c.FetchRecords(ctx, table, pageOpts)
			if err != nil {
				errs <- err
				return
			}
			if len(rows) == 0 {
				return
			}
			for _, r := range rows {
				select {
				case <-ctx.Done():
					errs <- ctx.Err()
					return
				case out <- r:
				}
			}
			if len(rows) < pageSize {
				return
			}
			offset += len(rows)
		}
	}()
	return out, errs
}

func (c *Connector) TrackChanges(ctx context.Context, table string, since string) ([]sources.ChangeEvent, error) {
	if err := validateIdent(table); err != nil {
		return nil, err
	}
	if err := validateIdent(c.watermarkColumn); err != nil {
		return nil, err
	}
	query := fmt.Sprintf("SELECT * FROM %s WHERE %s > %s ORDER BY %s ASC",
		c.quoteIdent(table), c.quoteIdent(c.watermarkColumn), c.placeholder(1), c.quoteIdent(c.watermarkColumn))
	rows, err := c.exec.QueryRows(ctx, query, since)
	if err != nil {
		return nil, err
	}
	events := make([]sources.ChangeEvent, 0, len(rows))
	for idx, r := range rows {
		ts := time.Now().UTC()
		if rawTS, ok := r[c.watermarkColumn]; ok {
			if t, isTime := rawTS.(time.Time); isTime {
				ts = t
			} else if parsed, err := time.Parse(time.RFC3339, fmt.Sprint(rawTS)); err == nil {
				ts = parsed
			}
		}
		id := fmt.Sprint(r["id"])
		if id == "<nil>" || id == "" {
			id = fmt.Sprintf("%d", idx)
		}
		events = append(events, sources.ChangeEvent{
			Collection: table,
			Operation:  "upsert",
			RecordID:   id,
			Timestamp:  ts,
			Record:     r,
		})
	}
	return events, nil
}

func (c *Connector) Close() error {
	if c.exec != nil {
		return c.exec.Close()
	}
	return nil
}
