// Package generic provides a database-agnostic in-memory, JSON, and CSV
// implementation of sources.Connector for Mode B ingestion and testing.
package generic

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/villefridus-ii-gitau/kenya-fhir/internal/jsonutil"
	"github.com/villefridus-ii-gitau/kenya-fhir/sources"
	store "github.com/villefridus-ii-gitau/kenya-fhir/sources/internal/records"
)

// Connector is a database-agnostic in-memory/JSON/CSV implementation of sources.Connector.
type Connector struct {
	mu          sync.RWMutex
	collections map[string][]map[string]any
}

// NewConnector initializes an empty generic Connector.
func NewConnector() *Connector {
	return &Connector{
		collections: make(map[string][]map[string]any),
	}
}

var errNilConnector = fmt.Errorf("generic connector is not initialized; use NewConnector")

// LoadJSON loads an array of JSON objects into the named collection.
func (c *Connector) LoadJSON(collection string, data []byte) error {
	if c == nil {
		return errNilConnector
	}
	if strings.TrimSpace(string(data)) == "null" {
		return fmt.Errorf("parsing JSON for %q: expected an array of objects or a single object, got null", collection)
	}
	var records []map[string]any
	if err := jsonutil.Unmarshal(data, &records); err != nil {
		// Try single object fallback
		var single map[string]any
		if singleErr := jsonutil.Unmarshal(data, &single); singleErr != nil {
			return fmt.Errorf("parsing JSON for %q: %w", collection, err)
		}
		records = []map[string]any{single}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensureCollections()
	c.collections[collection] = append(c.collections[collection], records...)
	return nil
}

// ensureCollections makes the zero value of Connector usable.
func (c *Connector) ensureCollections() {
	if c.collections == nil {
		c.collections = make(map[string][]map[string]any)
	}
}

// LoadCSV reads CSV rows using the header line as field names into the named collection.
func (c *Connector) LoadCSV(collection string, r io.Reader) error {
	if c == nil {
		return errNilConnector
	}
	cr := csv.NewReader(r)
	headers, err := cr.Read()
	if err != nil {
		return fmt.Errorf("reading CSV header: %w", err)
	}
	seenHeaders := make(map[string]bool, len(headers))
	for _, h := range headers {
		name := strings.TrimSpace(h)
		if seenHeaders[name] {
			return fmt.Errorf("duplicate CSV header %q", name)
		}
		seenHeaders[name] = true
	}
	var records []map[string]any
	for {
		row, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		rec := make(map[string]any, len(headers))
		for i, h := range headers {
			if i < len(row) {
				rec[strings.TrimSpace(h)] = row[i]
			}
		}
		records = append(records, rec)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensureCollections()
	c.collections[collection] = append(c.collections[collection], records...)
	return nil
}

// AddRecords appends plain map records to a collection.
func (c *Connector) AddRecords(collection string, records ...map[string]any) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensureCollections()
	for _, row := range records {
		c.collections[collection] = append(c.collections[collection], store.Clone(row))
	}
}

func (c *Connector) Name() string {
	if c == nil {
		return "generic:<nil>"
	}
	return "generic"
}

func (c *Connector) Connect(context.Context) error { return nil }

func (c *Connector) DiscoverSchema(context.Context) ([]sources.TableSchema, error) {
	if c == nil {
		return nil, errNilConnector
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]sources.TableSchema, 0, len(c.collections))
	for name, recs := range c.collections {
		colSet := make(map[string]string)
		for _, r := range recs {
			for k, v := range r {
				colSet[k] = fmt.Sprintf("%T", v)
			}
		}
		var cols []sources.ColumnSchema
		for k, dt := range colSet {
			cols = append(cols, sources.ColumnSchema{Name: k, DataType: dt, Nullable: true})
		}
		sort.Slice(cols, func(i, j int) bool { return cols[i].Name < cols[j].Name })
		out = append(out, sources.TableSchema{Name: name, Columns: cols})
	}
	return out, nil
}

func (c *Connector) FetchRecords(ctx context.Context, collection string, opts sources.QueryOptions) ([]map[string]any, error) {
	if c == nil {
		return nil, errNilConnector
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	recs, ok := c.collections[collection]
	if !ok {
		return nil, fmt.Errorf("collection %q not found", collection)
	}

	return store.Page(ctx, recs, opts.Filters, opts.OrderBy, opts.Limit, opts.Offset)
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
		recs, err := c.FetchRecords(ctx, collection, opts)
		if err != nil {
			errs <- err
			return
		}
		for _, r := range recs {
			select {
			case <-ctx.Done():
				errs <- ctx.Err()
				return
			case out <- r:
			}
		}
	}()
	return out, errs
}

func (c *Connector) TrackChanges(_ context.Context, collection, since string) ([]sources.ChangeEvent, error) {
	if c == nil {
		return nil, errNilConnector
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	recs, ok := c.collections[collection]
	if !ok {
		return nil, fmt.Errorf("collection %q not found", collection)
	}
	var events []sources.ChangeEvent
	for idx, r := range recs {
		tsStr, _ := r["updated_at"].(string)
		// Records without a watermark cannot be proven newer than since;
		// excluding them matches the SQL connector (NULL watermark) and
		// avoids silently re-syncing everything.
		if since != "" && (tsStr == "" || tsStr <= since) {
			continue
		}
		ts := time.Now().UTC()
		if parsed, err := time.Parse(time.RFC3339, tsStr); err == nil {
			ts = parsed
		}
		id := fmt.Sprint(r["id"])
		if id == "<nil>" || id == "" {
			id = fmt.Sprintf("%d", idx)
		}
		events = append(events, sources.ChangeEvent{
			Collection: collection,
			Operation:  "upsert",
			RecordID:   id,
			Timestamp:  ts,
			Record:     store.Clone(r),
		})
	}
	return events, nil
}

func (c *Connector) Close() error { return nil }
