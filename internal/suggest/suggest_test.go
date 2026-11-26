package suggest

import (
	"strings"
	"testing"
)

func TestClosestAndHint(t *testing.T) {
	candidates := []string{"core", "eclaims", "kps", "erx", "ems", "nccp"}
	cases := []struct {
		target string
		want   string
	}{
		{"coree", "core"},
		{"COR", "core"},
		{"  eclaimz ", "eclaims"},
		{"erry", "erx"},
		{"totally-unrelated-identifier", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := Closest(tc.target, candidates); got != tc.want {
			t.Errorf("Closest(%q) = %q, want %q", tc.target, got, tc.want)
		}
	}
	if hint := Hint("coree", candidates); !strings.Contains(hint, `did you mean "core"`) {
		t.Fatalf("Hint = %q", hint)
	}
	if hint := Hint("zzzzzzzzzzzz", candidates); hint != "" {
		t.Fatalf("unexpected hint for unrelated name: %q", hint)
	}
}

func TestClosestKeyAndBounds(t *testing.T) {
	m := map[string]int{"patient_mapping": 1, "encounter_mapping": 2}
	if got := ClosestKey("patient_mappng", m); got != "patient_mapping" {
		t.Fatalf("ClosestKey = %q", got)
	}
	if got := Closest(strings.Repeat("x", 257), []string{"core"}); got != "" {
		t.Fatalf("long target should not produce a suggestion, got %q", got)
	}
	if got := Closest("core", nil); got != "" {
		t.Fatalf("nil candidates should not produce a suggestion, got %q", got)
	}
}

func TestDistanceUnicode(t *testing.T) {
	if got := Distance("café", "cafe"); got != 1 {
		t.Fatalf("Distance(café, cafe) = %d", got)
	}
	if got := Distance("", "abc"); got != 3 {
		t.Fatalf("Distance('', abc) = %d", got)
	}
}
