// Package nosql provides a document-store implementation of sources.Connector
// for MongoDB, Redis JSON/Hash, CouchDB, and in-memory testing via DocumentStore.
package nosql

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/villefridus-ii-gitau/kenya-fhir/sources"
	"github.com/villefridus-ii-gitau/kenya-fhir/sources/internal/records"
)

// DocumentStore abstracts NoSQL backends (MongoDB, Redis JSON/Hash, CouchDB, etc.).
type DocumentStore interface {
	ListCollections(ctx context.Context) ([]string, error)
	Find(ctx context.Context, collection string, filter map[string]any, limit, offset int) ([]map[string]any, error)
	Changes(ctx context.Context, collection string, since string) ([]sources.ChangeEvent, error)
	Close() error
}

// MemoryDocumentStore provides a thread-safe reference DocumentStore for testing and local adapters.
type MemoryDocumentStore struct {
	mu   sync.RWMutex
	data map[string][]map[string]any
}

// NewMemoryDocumentStore initializes an empty in-memory DocumentStore.
func NewMemoryDocumentStore() *MemoryDocumentStore {
	return &MemoryDocumentStore{data: make(map[string][]map[string]any)}
}

// Insert appends one or more documents to the named collection.
func (m *MemoryDocumentStore) Insert(collection string, docs ...map[string]any) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data == nil {
		m.data = make(map[string][]map[string]any)
	}
	for _, doc := range docs {
		m.data[collection] = append(m.data[collection], records.Clone(doc))
	}
}

// ListCollections returns sorted collection names currently stored in memory.
func (m *MemoryDocumentStore) ListCollections(context.Context) ([]string, error) {
	if m == nil {
		return nil, fmt.Errorf("memory document store is not initialized; use NewMemoryDocumentStore")
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	cols := make([]string, 0, len(m.data))
	for k := range m.data {
		cols = append(cols, k)
	}
	sort.Strings(cols)
	return cols, nil
}

func (m *MemoryDocumentStore) Find(ctx context.Context, collection string, filter map[string]any, limit, offset int) ([]map[string]any, error) {
	return m.FindOrdered(ctx, collection, filter, "", limit, offset)
}

// FindOrdered is Find with ordering applied before pagination.
func (m *MemoryDocumentStore) FindOrdered(ctx context.Context, collection string, filter map[string]any, orderBy string, limit, offset int) ([]map[string]any, error) {
	if m == nil {
		return nil, fmt.Errorf("memory document store is not initialized; use NewMemoryDocumentStore")
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	docs, ok := m.data[collection]
	if !ok {
		return nil, fmt.Errorf("collection %q not found", collection)
	}
	return records.Page(ctx, docs, filter, orderBy, limit, offset)
}

func (m *MemoryDocumentStore) Changes(_ context.Context, collection, since string) ([]sources.ChangeEvent, error) {
	if m == nil {
		return nil, fmt.Errorf("memory document store is not initialized; use NewMemoryDocumentStore")
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	docs, ok := m.data[collection]
	if !ok {
		return nil, fmt.Errorf("collection %q not found", collection)
	}
	var events []sources.ChangeEvent
	for idx, d := range docs {
		tsStr, _ := d["updated_at"].(string)
		if since != "" && (tsStr == "" || tsStr <= since) {
			continue
		}
		id := fmt.Sprint(d["_id"])
		if id == "<nil>" || id == "" {
			id = fmt.Sprintf("%d", idx)
		}
		events = append(events, sources.ChangeEvent{
			Collection: collection,
			Operation:  "upsert",
			RecordID:   id,
			Timestamp:  time.Now().UTC(),
			Record:     records.Clone(d),
		})
	}
	return events, nil
}

func (m *MemoryDocumentStore) Close() error { return nil }

// Connector implements sources.Connector for NoSQL document and key-value stores.
type Connector struct {
	driverName string
	store      DocumentStore
}

// NormalizeDriver canonicalizes a user-supplied NoSQL provider name: casing
// and surrounding whitespace are removed and the common abbreviation "mongo"
// maps to "mongodb". Unknown names are returned lower-cased as spelled; the
// name is a label for the caller-supplied DocumentStore, so custom backends
// remain allowed.
func NormalizeDriver(driverName string) string {
	name := strings.ToLower(strings.TrimSpace(driverName))
	if name == "mongo" {
		name = "mongodb"
	}
	return name
}

// NewConnector constructs a NoSQL source Connector.
func NewConnector(driverName string, store DocumentStore) *Connector {
	driverName = NormalizeDriver(driverName)
	if driverName == "" {
		driverName = "mongodb"
	}
	return &Connector{driverName: driverName, store: store}
}

func (c *Connector) Name() string {
	if c == nil {
		return "nosql:<nil>"
	}
	return "nosql:" + c.driverName
}

// requireStore rejects both a plain nil and an interface holding a typed nil
// pointer, which would otherwise panic on the first database call.
func (c *Connector) requireStore() (DocumentStore, error) {
	if c == nil || c.store == nil {
		return nil, fmt.Errorf("nosql connector has no DocumentStore; pass one to NewConnector")
	}
	v := reflect.ValueOf(c.store)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		if v.IsNil() {
			return nil, fmt.Errorf("nosql connector has a nil DocumentStore; pass one to NewConnector")
		}
	}
	return c.store, nil
}

func (c *Connector) Connect(context.Context) (err error) {
	_, err = c.requireStore()
	return err
}

func (c *Connector) DiscoverSchema(ctx context.Context) ([]sources.TableSchema, error) {
	store, err := c.requireStore()
	if err != nil {
		return nil, err
	}
	cols, err := store.ListCollections(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]sources.TableSchema, 0, len(cols))
	for _, col := range cols {
		sample, err := store.Find(ctx, col, nil, 5, 0)
		if err != nil {
			return nil, err
		}
		fieldTypes := make(map[string]string)
		for _, doc := range sample {
			for k, v := range doc {
				fieldTypes[k] = fmt.Sprintf("%T", v)
			}
		}
		var columns []sources.ColumnSchema
		for k, dt := range fieldTypes {
			columns = append(columns, sources.ColumnSchema{Name: k, DataType: dt, Nullable: true})
		}
		sort.Slice(columns, func(i, j int) bool { return columns[i].Name < columns[j].Name })
		out = append(out, sources.TableSchema{Name: col, Columns: columns})
	}
	return out, nil
}

func (c *Connector) FetchRecords(ctx context.Context, collection string, opts sources.QueryOptions) ([]map[string]any, error) {
	store, err := c.requireStore()
	if err != nil {
		return nil, err
	}
	if mem, ok := store.(*MemoryDocumentStore); ok {
		return mem.FindOrdered(ctx, collection, opts.Filters, opts.OrderBy, opts.Limit, opts.Offset)
	}
	rows, err := store.Find(ctx, collection, opts.Filters, opts.Limit, opts.Offset)
	if err != nil {
		return nil, err
	}
	// Custom stores paginate internally and cannot be ordered here before
	// their limit applies; sort the returned page so OrderBy is never
	// silently ignored.
	if opts.OrderBy != "" {
		records.Sort(rows, opts.OrderBy)
	}
	return rows, nil
}

func (c *Connector) StreamRecords(ctx context.Context, collection string, opts sources.QueryOptions) (<-chan map[string]any, <-chan error) {
	out := make(chan map[string]any)
	errs := make(chan error, 1)
	go func() {
		defer close(out)
		defer close(errs)
		if ctx == nil {
			ctx = context.Background()
		}
		store, err := c.requireStore()
		if err != nil {
			errs <- err
			return
		}
		docs, err := store.Find(ctx, collection, opts.Filters, opts.Limit, opts.Offset)
		if err != nil {
			errs <- err
			return
		}
		for _, d := range docs {
			select {
			case <-ctx.Done():
				errs <- ctx.Err()
				return
			case out <- d:
			}
		}
	}()
	return out, errs
}

func (c *Connector) TrackChanges(ctx context.Context, collection, since string) ([]sources.ChangeEvent, error) {
	store, err := c.requireStore()
	if err != nil {
		return nil, err
	}
	return store.Changes(ctx, collection, since)
}

func (c *Connector) Close() error {
	if store, err := c.requireStore(); err == nil {
		return store.Close()
	}
	return nil
}
