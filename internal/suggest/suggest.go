// Package suggest provides small, dependency-free "did you mean" helpers used
// by public APIs to turn mistyped identifiers into actionable errors.
//
// It deliberately lives in internal/ so every package in this module can share
// the same distance/threshold semantics without exposing another public API.
package suggest

import (
	"fmt"
	"sort"
	"strings"
)

// maxInputLen bounds work done on caller-controlled strings. Above this length
// we do not attempt a suggestion; the original error is still returned.
const maxInputLen = 256

// Closest returns the candidate nearest to target (case-insensitive, whitespace
// trimmed) or "" when there is no sufficiently close match. Empty targets and
// empty candidate lists are handled explicitly so callers never need to guard.
func Closest(target string, candidates []string) string {
	if len(target) == 0 || len(target) > maxInputLen || len(candidates) == 0 {
		return ""
	}
	needle := strings.ToLower(strings.TrimSpace(target))
	if needle == "" {
		return ""
	}
	best := ""
	bestDist := int(^uint(0) >> 1)
	for _, candidate := range candidates {
		if candidate == "" || len(candidate) > maxInputLen {
			continue
		}
		d := Distance(needle, strings.ToLower(strings.TrimSpace(candidate)))
		if d < bestDist {
			bestDist = d
			best = candidate
		}
	}
	if best == "" || bestDist > Threshold(needle) {
		return ""
	}
	return best
}

// ClosestKey is Closest over the keys of a map. Keys are sorted first so the
// result is deterministic when two candidates are equally close.
func ClosestKey[V any](target string, candidates map[string]V) string {
	keys := make([]string, 0, len(candidates))
	for k := range candidates {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return Closest(target, keys)
}

// Hint formats an optional "(did you mean ...?)" suffix for error messages.
// It returns the empty string when no close candidate exists.
func Hint(target string, candidates []string) string {
	if match := Closest(target, candidates); match != "" {
		return fmt.Sprintf(" (did you mean %q?)", match)
	}
	return ""
}

// KeyHint is Hint over the keys of a map.
func KeyHint[V any](target string, candidates map[string]V) string {
	if match := ClosestKey(target, candidates); match != "" {
		return fmt.Sprintf(" (did you mean %q?)", match)
	}
	return ""
}

// Threshold is the maximum edit distance allowed for a suggestion. Short
// identifiers require an exact-ish match; longer ones tolerate more typos.
func Threshold(s string) int {
	return max(1, min(6, len(s)/2))
}

// Distance computes the Unicode-aware Levenshtein edit distance between a and b.
func Distance(a, b string) int {
	if a == b {
		return 0
	}
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 {
		return len(rb)
	}
	if len(rb) == 0 {
		return len(ra)
	}
	prev := make([]int, len(rb)+1)
	curr := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		curr[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			ins := curr[j-1] + 1
			del := prev[j] + 1
			sub := prev[j-1] + cost
			curr[j] = min(ins, min(del, sub))
		}
		prev, curr = curr, prev
	}
	return prev[len(rb)]
}
