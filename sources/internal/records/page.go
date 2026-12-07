// Package records implements pagination for the in-memory source connectors.
package records

import (
	"context"
	"fmt"
	"maps"
	"slices"
)

// Clone copies a record's mutable JSON fields before it crosses the store boundary.
func Clone(row map[string]any) map[string]any {
	out := maps.Clone(row)
	for k, v := range out {
		out[k] = cloneValue(v)
	}
	return out
}

func cloneValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		return Clone(x)
	case map[string]string:
		return maps.Clone(x)
	case []string:
		return slices.Clone(x)
	case []byte:
		return slices.Clone(x)
	case []map[string]any:
		out := make([]map[string]any, len(x))
		for i, row := range x {
			out[i] = Clone(row)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = cloneValue(item)
		}
		return out
	default:
		return v
	}
}

// Page visits only as many matching records as the caller requested.
func Page(ctx context.Context, rows []map[string]any, filters map[string]any, limit, offset int) ([]map[string]any, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if limit < 0 || offset < 0 {
		return nil, fmt.Errorf("limit and offset must be nonnegative")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(filters) == 0 {
		rows = rows[min(offset, len(rows)):]
		if limit > 0 {
			rows = rows[:min(limit, len(rows))]
		}
		offset = 0
	}
	out := make([]map[string]any, 0)
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !matches(row, filters) {
			continue
		}
		if offset > 0 {
			offset--
			continue
		}
		out = append(out, Clone(row))
		if limit > 0 && len(out) == limit {
			break
		}
	}
	return out, nil
}

func matches(row, filters map[string]any) bool {
	for k, expected := range filters {
		if fmt.Sprint(row[k]) != fmt.Sprint(expected) {
			return false
		}
	}
	return true
}
