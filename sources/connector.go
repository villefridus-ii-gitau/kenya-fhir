// Package sources defines the pluggable Mode B data-source contract (Connector)
// for schema discovery, paginated reads, streaming, and incremental change tracking.
// Mode A transformation callers do not depend on this package.
package sources

import (
	"context"
	"reflect"
	"time"
)

// ColumnSchema describes a field or column discovered from a source database or collection.
type ColumnSchema struct {
	Name     string `json:"name"`
	DataType string `json:"data_type"`
	Nullable bool   `json:"nullable"`
	IsKey    bool   `json:"is_key,omitempty"`
}

// TableSchema describes a table, collection, or dataset exposed by a source Connector.
type TableSchema struct {
	Name    string         `json:"name"`
	Columns []ColumnSchema `json:"columns"`
}

// QueryOptions configures pagination, filtering, and ordering when reading from a source.
type QueryOptions struct {
	Limit   int            `json:"limit,omitempty"`
	Offset  int            `json:"offset,omitempty"`
	Filters map[string]any `json:"filters,omitempty"`
	OrderBy string         `json:"order_by,omitempty"`
}

// ChangeEvent represents an incremental change record captured from a source.
type ChangeEvent struct {
	Collection string         `json:"collection"`
	Operation  string         `json:"operation"` // insert, update, delete
	RecordID   string         `json:"record_id"`
	Timestamp  time.Time      `json:"timestamp"`
	Record     map[string]any `json:"record"`
}

// Connector defines the pluggable Mode B database/source integration contract.
// Mode A callers do not need any Connector.
type Connector interface {
	Name() string
	Connect(ctx context.Context) error
	DiscoverSchema(ctx context.Context) ([]TableSchema, error)
	FetchRecords(ctx context.Context, collection string, opts QueryOptions) ([]map[string]any, error)
	StreamRecords(ctx context.Context, collection string, opts QueryOptions) (<-chan map[string]any, <-chan error)
	TrackChanges(ctx context.Context, collection string, since string) ([]ChangeEvent, error)
	Close() error
}

// IsNilConnector reports whether c is nil, including the common mistake of an
// interface holding a typed nil pointer (for example `var c *sql.Connector;
// WithSource(cfg, c)`). Such a value passes `c == nil` but panics on first use.
func IsNilConnector(c Connector) bool {
	if c == nil {
		return true
	}
	v := reflect.ValueOf(c)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}
