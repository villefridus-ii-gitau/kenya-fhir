// Package nosql provides a document-store implementation of sources.Connector
// for MongoDB, Redis JSON/Hash, CouchDB, and in-memory testing via DocumentStore.
package nosql

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/kenya-fhir/kenya-fhir/sources"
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
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[collection] = append(m.data[collection], docs...)
}

// ListCollections returns sorted collection names currently stored in memory.
func (m *MemoryDocumentStore) ListCollections(context.Context) ([]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cols := make([]string, 0, len(m.data))
	for k := range m.data {
		cols = append(cols, k)
	}
	sort.Strings(cols)
	return cols, nil
}

func (m *MemoryDocumentStore) Find(_ context.Context, collection string, filter map[string]any, limit, offset int) ([]map[string]any, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	docs, ok := m.data[collection]
	if !ok {
		return nil, fmt.Errorf("collection %q not found", collection)
	}
	var out []map[string]any
	for _, doc := range docs {
		match := true
		for k, v := range filter {
			if fmt.Sprint(doc[k]) != fmt.Sprint(v) {
				match = false
				break
			}
		}
		if match {
			out = append(out, doc)
		}
	}
	if offset > len(out) {
		return []map[string]any{}, nil
	}
	end := len(out)
	if limit > 0 && offset+limit < end {
		end = offset + limit
	}
	return out[offset:end], nil
}

func (m *MemoryDocumentStore) Changes(_ context.Context, collection, since string) ([]sources.ChangeEvent, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	docs := m.data[collection]
	var events []sources.ChangeEvent
	for idx, d := range docs {
		tsStr, _ := d["updated_at"].(string)
		if since != "" && tsStr != "" && tsStr <= since {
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
			Record:     d,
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

// NewConnector constructs a NoSQL source Connector.
func NewConnector(driverName string, store DocumentStore) *Connector {
	if driverName == "" {
		driverName = "mongodb"
	}
	return &Connector{driverName: driverName, store: store}
}

func (c *Connector) Name() string { return "nosql:" + c.driverName }

func (c *Connector) Connect(context.Context) error {
	if c.store == nil {
		return fmt.Errorf("nosql connector has nil DocumentStore")
	}
	return nil
}

func (c *Connector) DiscoverSchema(ctx context.Context) ([]sources.TableSchema, error) {
	cols, err := c.store.ListCollections(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]sources.TableSchema, 0, len(cols))
	for _, col := range cols {
		sample, err := c.store.Find(ctx, col, nil, 5, 0)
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
	return c.store.Find(ctx, collection, opts.Filters, opts.Limit, opts.Offset)
}

func (c *Connector) StreamRecords(ctx context.Context, collection string, opts sources.QueryOptions) (<-chan map[string]any, <-chan error) {
	out := make(chan map[string]any)
	errs := make(chan error, 1)
	go func() {
		defer close(out)
		defer close(errs)
		docs, err := c.FetchRecords(ctx, collection, opts)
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
	return c.store.Changes(ctx, collection, since)
}

func (c *Connector) Close() error {
	if c.store != nil {
		return c.store.Close()
	}
	return nil
}
