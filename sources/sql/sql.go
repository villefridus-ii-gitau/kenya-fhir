// Package sql provides a dialect-aware SQL implementation of sources.Connector
// supporting PostgreSQL, MySQL/MariaDB, SQLite, SQL Server, and Oracle via
// database/sql or a custom QueryExecutor.
package sql

import (
	"context"
	stdsql "database/sql"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/villefridus-ii-gitau/kenya-fhir/internal/suggest"
	"github.com/villefridus-ii-gitau/kenya-fhir/sources"
	"github.com/villefridus-ii-gitau/kenya-fhir/sources/internal/records"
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

// dialectAliases maps common user spellings of a dialect to its canonical
// value. Lookup is case-insensitive and ignores surrounding whitespace.
var dialectAliases = map[string]Dialect{
	"postgres":   DialectPostgres,
	"postgresql": DialectPostgres,
	"pgsql":      DialectPostgres,
	"mysql":      DialectMySQL,
	"mariadb":    DialectMySQL,
	"sqlite":     DialectSQLite,
	"sqlite3":    DialectSQLite,
	"sqlserver":  DialectSQLServer,
	"sql-server": DialectSQLServer,
	"mssql":      DialectSQLServer,
	"oracle":     DialectOracle,
}

var knownDialects = []string{
	string(DialectPostgres), string(DialectMySQL), string(DialectSQLite),
	string(DialectSQLServer), string(DialectOracle),
}

// NormalizeDialect canonicalizes a user-supplied dialect name. The second
// result reports whether the name was recognized.
func NormalizeDialect(d Dialect) (Dialect, bool) {
	canonical, ok := dialectAliases[strings.ToLower(strings.TrimSpace(string(d)))]
	return canonical, ok
}

func unknownDialectError(d Dialect) error {
	return fmt.Errorf("unknown SQL dialect %q (allowed: %s)%s", d, strings.Join(knownDialects, ", "),
		suggest.Hint(string(d), knownDialectNames()))
}

func knownDialectNames() []string {
	names := make([]string, 0, len(dialectAliases))
	for name := range dialectAliases {
		names = append(names, name)
	}
	return names
}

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
	if d == nil || d.DB == nil {
		return fmt.Errorf("DBExecutor has no database; pass a *sql.DB to NewFromStdDB")
	}
	return d.DB.PingContext(ctx)
}

func (d *DBExecutor) QueryRows(ctx context.Context, query string, args ...any) ([]map[string]any, error) {
	var result []map[string]any
	err := d.readRows(ctx, query, args, func(row map[string]any) error {
		result = append(result, row)
		return nil
	})
	return result, err
}

func (d *DBExecutor) readRows(ctx context.Context, query string, args []any, emit func(map[string]any) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if d == nil || d.DB == nil {
		return fmt.Errorf("DBExecutor has no database; pass a *sql.DB to NewFromStdDB")
	}
	rows, err := d.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return err
	}

	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		row := make(map[string]any, len(cols))
		for i, col := range cols {
			if b, ok := vals[i].([]byte); ok {
				row[col] = string(b)
			} else {
				row[col] = vals[i]
			}
		}
		if err := emit(row); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (d *DBExecutor) Close() error {
	if d == nil || d.DB == nil {
		return fmt.Errorf("DBExecutor has no database; pass a *sql.DB to NewFromStdDB")
	}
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
// The dialect is canonicalized (case, whitespace and common aliases such as
// "postgresql"); an unrecognized dialect is retained as spelled so the first
// operation can report it with a suggestion instead of silently generating
// wrongly-quoted SQL.
func NewConnector(dialect Dialect, schemaName string, exec QueryExecutor) *Connector {
	if canonical, ok := NormalizeDialect(dialect); ok {
		dialect = canonical
	}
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

// requireDialect rejects empty or misspelled dialects before any SQL is built.
func (c *Connector) requireDialect() error {
	if c == nil {
		return fmt.Errorf("sql connector is not initialized; use NewConnector")
	}
	if _, ok := NormalizeDialect(c.dialect); !ok {
		if strings.TrimSpace(string(c.dialect)) == "" {
			return fmt.Errorf("SQL dialect is required (allowed: %s)", strings.Join(knownDialects, ", "))
		}
		return unknownDialectError(c.dialect)
	}
	return nil
}

// NewFromStdDB wraps a standard *database/sql.DB.
func NewFromStdDB(dialect Dialect, schemaName string, db *stdsql.DB) *Connector {
	return NewConnector(dialect, schemaName, &DBExecutor{DB: db})
}

// Open opens a database/sql connection for the given dialect and DSN and verifies
// connectivity with a 15-second deadline. Callers must register the matching SQL driver
// (for example by blank-importing github.com/villefridus-ii-gitau/kenya-fhir/sources/sql/drivers).
func Open(dialect Dialect, dsn, schemaName string) (*Connector, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return OpenContext(ctx, dialect, dsn, schemaName)
}

// OpenContext opens a database connection and verifies it within ctx. Callers
// must register the matching driver as for Open.
func OpenContext(ctx context.Context, dialect Dialect, dsn, schemaName string) (*Connector, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	canonical, recognized := NormalizeDialect(dialect)
	if !recognized {
		return nil, unknownDialectError(dialect)
	}
	dialect = canonical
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
	if err := conn.Connect(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("connecting to %s database: %w", dialect, err)
	}
	return conn, nil
}

func (c *Connector) Name() string {
	if c == nil {
		return "sql:<nil>"
	}
	return "sql:" + string(c.dialect)
}

// requireExec rejects both a plain nil and an interface holding a typed nil
// pointer, which would otherwise panic on the first database call.
func (c *Connector) requireExec() (QueryExecutor, error) {
	if c == nil || c.exec == nil {
		return nil, fmt.Errorf("sql connector has no QueryExecutor; pass one to NewConnector")
	}
	v := reflect.ValueOf(c.exec)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		if v.IsNil() {
			return nil, fmt.Errorf("sql connector has a nil QueryExecutor; pass one to NewConnector")
		}
	}
	if db, ok := c.exec.(*DBExecutor); ok && db.DB == nil {
		return nil, fmt.Errorf("sql connector has no database; pass a *sql.DB to NewFromStdDB")
	}
	return c.exec, nil
}

func (c *Connector) Connect(ctx context.Context) error {
	if err := c.requireDialect(); err != nil {
		return err
	}
	exec, err := c.requireExec()
	if err != nil {
		return err
	}
	return exec.PingContext(ctx)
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
		return "`" + strings.ReplaceAll(id, "`", "``") + "`"
	case DialectSQLServer:
		return "[" + strings.ReplaceAll(id, "]", "]]") + "]"
	default:
		return `"` + strings.ReplaceAll(id, `"`, `""`) + `"`
	}
}

func (c *Connector) schemaPrefix() (string, error) {
	if c.schemaName == "" {
		return "", nil
	}
	if strings.ContainsRune(c.schemaName, 0) {
		return "", fmt.Errorf("SQL schema name contains a null byte")
	}
	return c.quoteIdent(c.schemaName) + ".", nil
}

func (c *Connector) qualifiedTable(table string) (string, error) {
	if err := validateIdent(table); err != nil {
		return "", err
	}
	prefix, err := c.schemaPrefix()
	if err != nil {
		return "", err
	}
	return prefix + c.quoteIdent(table), nil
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
	if ctx == nil {
		ctx = context.Background()
	}
	if err := c.requireDialect(); err != nil {
		return nil, err
	}
	if _, err := c.requireExec(); err != nil {
		return nil, err
	}
	if c.dialect == DialectSQLite {
		return c.discoverSQLiteSchema(ctx)
	}
	scope := c.placeholder(1)
	var args []any
	switch {
	case c.schemaName != "":
		args = []any{c.schemaName}
	case c.dialect == DialectMySQL:
		scope = "DATABASE()"
	case c.dialect == DialectSQLServer:
		scope = "SCHEMA_NAME()"
	case c.dialect == DialectOracle:
		scope = "SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA')"
	default:
		return nil, fmt.Errorf("no schema configured for dialect %q", c.dialect)
	}
	query := "SELECT table_name AS table_name, column_name AS column_name, data_type AS data_type, is_nullable AS is_nullable FROM information_schema.columns WHERE table_schema = " + scope + " ORDER BY table_name, ordinal_position"
	if c.dialect == DialectOracle {
		query = `SELECT table_name AS "table_name", column_name AS "column_name", data_type AS "data_type", nullable AS "is_nullable" FROM all_tab_columns WHERE owner = ` + scope + " ORDER BY table_name, column_id"
	}

	exec, err := c.requireExec()
	if err != nil {
		return nil, err
	}
	rows, err := exec.QueryRows(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("discovering SQL schema: %w", err)
	}

	byTable := make(map[string][]sources.ColumnSchema)
	for _, r := range rows {
		tbl := fmt.Sprint(r["table_name"])
		col := fmt.Sprint(r["column_name"])
		dt := fmt.Sprint(r["data_type"])
		nullFlag := fmt.Sprint(r["is_nullable"])
		nullable := strings.EqualFold(nullFlag, "YES") || nullFlag == "Y"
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
	exec, err := c.requireExec()
	if err != nil {
		return nil, err
	}
	prefix, err := c.schemaPrefix()
	if err != nil {
		return nil, err
	}
	tblRows, err := exec.QueryRows(ctx, "SELECT name FROM "+prefix+"sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name")
	if err != nil {
		return nil, fmt.Errorf("discovering SQLite tables: %w", err)
	}
	tables := make([]sources.TableSchema, 0, len(tblRows))
	for _, tr := range tblRows {
		tbl := fmt.Sprint(tr["name"])
		if err := validateIdent(tbl); err != nil {
			return nil, err
		}
		pragmaRows, err := exec.QueryRows(ctx, fmt.Sprintf("PRAGMA %stable_info(%s)", prefix, c.quoteIdent(tbl)))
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
	if ctx == nil {
		ctx = context.Background()
	}
	exec, err := c.requireExec()
	if err != nil {
		return nil, err
	}
	query, args, err := c.recordsQuery(table, opts)
	if err != nil {
		return nil, err
	}
	return exec.QueryRows(ctx, query, args...)
}

func (c *Connector) recordsQuery(table string, opts sources.QueryOptions) (string, []any, error) {
	if err := c.requireDialect(); err != nil {
		return "", nil, err
	}
	if opts.Limit < 0 || opts.Offset < 0 {
		return "", nil, fmt.Errorf("limit and offset must be nonnegative")
	}
	qualified, err := c.qualifiedTable(table)
	if err != nil {
		return "", nil, err
	}
	var sb strings.Builder
	sb.WriteString("SELECT * FROM ")
	sb.WriteString(qualified)

	var args []any
	argIdx := 1
	if len(opts.Filters) > 0 {
		keys := make([]string, 0, len(opts.Filters))
		for k := range opts.Filters {
			if err := validateIdent(k); err != nil {
				return "", nil, err
			}
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var conds []string
		for _, k := range keys {
			if opts.Filters[k] == nil {
				conds = append(conds, fmt.Sprintf("%s IS NULL", c.quoteIdent(k)))
				continue
			}
			conds = append(conds, fmt.Sprintf("%s = %s", c.quoteIdent(k), c.placeholder(argIdx)))
			args = append(args, opts.Filters[k])
			argIdx++
		}
		sb.WriteString(" WHERE ")
		sb.WriteString(strings.Join(conds, " AND "))
	}

	if opts.OrderBy != "" {
		field, desc := records.ParseOrderBy(opts.OrderBy)
		if err := validateIdent(field); err != nil {
			return "", nil, err
		}
		sb.WriteString(" ORDER BY ")
		sb.WriteString(c.quoteIdent(field))
		if desc {
			sb.WriteString(" DESC")
		}
	}
	switch c.dialect {
	case DialectSQLServer, DialectOracle:
		if opts.Offset > 0 || opts.Limit > 0 {
			if opts.OrderBy == "" && c.dialect == DialectSQLServer {
				sb.WriteString(" ORDER BY (SELECT NULL)")
			}
			fmt.Fprintf(&sb, " OFFSET %d ROWS", opts.Offset)
			if opts.Limit > 0 {
				fmt.Fprintf(&sb, " FETCH NEXT %d ROWS ONLY", opts.Limit)
			}
		}
	default:
		if opts.Limit > 0 {
			fmt.Fprintf(&sb, " LIMIT %d", opts.Limit)
		} else if opts.Offset > 0 {
			switch c.dialect {
			case DialectSQLite:
				sb.WriteString(" LIMIT -1")
			case DialectMySQL:
				sb.WriteString(" LIMIT 18446744073709551615")
			}
		}
		if opts.Offset > 0 {
			fmt.Fprintf(&sb, " OFFSET %d", opts.Offset)
		}
	}
	return sb.String(), args, nil
}

// StreamRecords uses one cursor with database/sql and applies opts.Limit in SQL.
// For a custom QueryExecutor, opts.Limit is a total cap on streamed rows
// (fetched in pages of at most Limit, like FetchRecords would return).
func (c *Connector) StreamRecords(ctx context.Context, table string, opts sources.QueryOptions) (<-chan map[string]any, <-chan error) {
	out := make(chan map[string]any)
	errs := make(chan error, 1)
	go func() {
		defer close(out)
		defer close(errs)
		if ctx == nil {
			ctx = context.Background()
		}
		if opts.Limit < 0 || opts.Offset < 0 {
			errs <- fmt.Errorf("limit and offset must be nonnegative")
			return
		}
		exec, err := c.requireExec()
		if err != nil {
			errs <- err
			return
		}
		if db, ok := exec.(*DBExecutor); ok {
			// A single cursor keeps one snapshot and avoids rescanning earlier pages.
			query, args, err := c.recordsQuery(table, opts)
			if err == nil {
				err = db.readRows(ctx, query, args, func(row map[string]any) error {
					select {
					case <-ctx.Done():
						return ctx.Err()
					case out <- row:
						return nil
					}
				})
			}
			if err != nil {
				errs <- err
			}
			return
		}
		pageSize := opts.Limit
		if pageSize <= 0 {
			pageSize = 100
		}
		remaining := opts.Limit // total cap; <= 0 means unlimited
		offset := opts.Offset
		for {
			pageOpts := opts
			pageOpts.Limit = pageSize
			if remaining > 0 && pageOpts.Limit > remaining {
				pageOpts.Limit = remaining
			}
			pageOpts.Offset = offset
			rows, err := c.FetchRecords(ctx, table, pageOpts)
			if err != nil {
				errs <- err
				return
			}
			if len(rows) == 0 {
				return
			}
			// Never emit more than the cap, even if an executor returns
			// more rows than requested.
			emit := rows
			if remaining > 0 && len(emit) > remaining {
				emit = emit[:remaining]
			}
			for _, r := range emit {
				select {
				case <-ctx.Done():
					errs <- ctx.Err()
					return
				case out <- r:
				}
			}
			if remaining > 0 {
				remaining -= len(emit)
				if remaining <= 0 {
					return
				}
			}
			// Terminate on an empty page rather than a short one: custom
			// executors may legitimately return short pages.
			offset += len(rows)
		}
	}()
	return out, errs
}

func (c *Connector) TrackChanges(ctx context.Context, table string, since string) ([]sources.ChangeEvent, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := c.requireDialect(); err != nil {
		return nil, err
	}
	exec, err := c.requireExec()
	if err != nil {
		return nil, err
	}
	qualified, err := c.qualifiedTable(table)
	if err != nil {
		return nil, err
	}
	if err := validateIdent(c.watermarkColumn); err != nil {
		return nil, err
	}
	query := fmt.Sprintf("SELECT * FROM %s WHERE %s > %s ORDER BY %s ASC",
		qualified, c.quoteIdent(c.watermarkColumn), c.placeholder(1), c.quoteIdent(c.watermarkColumn))
	rows, err := exec.QueryRows(ctx, query, since)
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
	if exec, err := c.requireExec(); err == nil {
		return exec.Close()
	}
	return nil
}
