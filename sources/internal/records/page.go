// Package records implements pagination for the in-memory source connectors.
package records

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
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

// ParseOrderBy splits an OrderBy spelling such as "name", "name DESC" or
// "name asc" into its field and direction. Anything else is treated as a
// bare field name (the SQL connector rejects it as an unsafe identifier).
func ParseOrderBy(orderBy string) (field string, desc bool) {
	parts := strings.Fields(strings.TrimSpace(orderBy))
	if len(parts) == 2 {
		switch strings.ToUpper(parts[1]) {
		case "DESC":
			return parts[0], true
		case "ASC":
			return parts[0], false
		}
	}
	return strings.TrimSpace(orderBy), false
}

// Sort orders rows by field (ascending unless orderBy ends with DESC).
// Missing/nil values sort last ascending; numbers compare numerically.
func Sort(rows []map[string]any, orderBy string) {
	field, desc := ParseOrderBy(orderBy)
	if field == "" {
		return
	}
	sort.SliceStable(rows, func(i, j int) bool {
		c := CompareValues(rows[i][field], rows[j][field])
		if desc {
			return c > 0
		}
		return c < 0
	})
}

// CompareValues orders two cell values: nils last, then numbers numerically,
// then strings lexically, mirroring SQL ORDER BY for the common cases.
func CompareValues(a, b any) int {
	if a == nil && b == nil {
		return 0
	}
	if a == nil {
		return 1
	}
	if b == nil {
		return -1
	}
	if fa, ok := numericValue(a); ok {
		if fb, ok := numericValue(b); ok {
			switch {
			case fa < fb:
				return -1
			case fa > fb:
				return 1
			default:
				return 0
			}
		}
	}
	if sa, ok := a.(string); ok {
		if sb, ok := b.(string); ok {
			return strings.Compare(sa, sb)
		}
	}
	if ba, ok := a.(bool); ok {
		if bb, ok := b.(bool); ok {
			switch {
			case ba == bb:
				return 0
			case !ba:
				return -1
			default:
				return 1
			}
		}
	}
	return strings.Compare(fmt.Sprint(a), fmt.Sprint(b))
}

func numericValue(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int8:
		return float64(n), true
	case int16:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint:
		return float64(n), true
	case uint8:
		return float64(n), true
	case uint16:
		return float64(n), true
	case uint32:
		return float64(n), true
	case uint64:
		return float64(n), true
	case float32:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}

// Page returns the requested window of rows matching filters, ordered by
// orderBy when set. A nil filter value matches rows where the field is
// absent or nil (SQL IS NULL semantics, consistent across connectors).
func Page(ctx context.Context, rows []map[string]any, filters map[string]any, orderBy string, limit, offset int) ([]map[string]any, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if limit < 0 || offset < 0 {
		return nil, fmt.Errorf("limit and offset must be nonnegative")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	matched := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if matches(row, filters) {
			matched = append(matched, row)
		}
	}
	Sort(matched, orderBy)
	if offset >= len(matched) {
		return []map[string]any{}, nil
	}
	matched = matched[offset:]
	if limit > 0 && len(matched) > limit {
		matched = matched[:limit]
	}
	out := make([]map[string]any, 0, len(matched))
	for _, row := range matched {
		out = append(out, Clone(row))
	}
	return out, nil
}

func matches(row, filters map[string]any) bool {
	for k, expected := range filters {
		if expected == nil {
			if v, present := row[k]; present && v != nil {
				return false
			}
			continue
		}
		if fmt.Sprint(row[k]) != fmt.Sprint(expected) {
			return false
		}
	}
	return true
}
