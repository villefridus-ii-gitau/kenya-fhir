package verify

import (
	"fmt"
	"strings"

	"github.com/villefridus-ii-gitau/kenya-fhir/validation"
)

// SchemaWarning alerts the caller when a database table is missing columns referenced by a mapping.
type SchemaWarning struct {
	CaseName         string   `json:"case_name"`
	Table            string   `json:"table"`
	Mapping          string   `json:"mapping"`
	MissingColumns   []string `json:"missing_columns"`
	AvailableColumns []string `json:"available_columns"`
	Message          string   `json:"message"`
}

// AssertionFailure describes a single mismatch between expected and actual API output.
type AssertionFailure struct {
	Check    string `json:"check"`
	Path     string `json:"path,omitempty"`
	Expected any    `json:"expected,omitempty"`
	Actual   any    `json:"actual,omitempty"`
	Message  string `json:"message"`
}

// RecordResult records the HTTP API request, status, assertions, and FHIR validation
// outcome for a single input row or inline record.
type RecordResult struct {
	Index            int                `json:"index"`
	RecordID         string             `json:"record_id,omitempty"`
	Method           string             `json:"method"`
	URL              string             `json:"url"`
	StatusCode       int                `json:"status_code"`
	Passed           bool               `json:"passed"`
	Failures         []AssertionFailure `json:"failures,omitempty"`
	ValidationIssues []validation.Issue `json:"validation_issues,omitempty"`
	Response         map[string]any     `json:"response,omitempty"`
}

// CaseResult aggregates results and schema warnings for one TestCase.
type CaseResult struct {
	Name           string          `json:"name"`
	RouteID        string          `json:"route_id,omitempty"`
	Table          string          `json:"table,omitempty"`
	TotalRecords   int             `json:"total_records"`
	PassedRecords  int             `json:"passed_records"`
	FailedRecords  int             `json:"failed_records"`
	SchemaWarnings []SchemaWarning `json:"schema_warnings,omitempty"`
	Records        []RecordResult  `json:"records,omitempty"`
	Error          string          `json:"error,omitempty"`
}

// VerificationReport summarizes the outcome of running an entire VerifySuite.
type VerificationReport struct {
	SuiteName     string       `json:"suite_name"`
	Passed        bool         `json:"passed"`
	TotalCases    int          `json:"total_cases"`
	TotalRecords  int          `json:"total_records"`
	PassedRecords int          `json:"passed_records"`
	FailedRecords int          `json:"failed_records"`
	Cases         []CaseResult `json:"cases"`
}

// FormatText renders a human-readable verification report highlighting failed assertions,
// missing database columns, and FHIR conformance validation errors.
func (r *VerificationReport) FormatText() string {
	var sb strings.Builder
	overall := "PASS"
	if !r.Passed {
		overall = "FAIL"
	}
	fmt.Fprintf(&sb, "=== Kenya FHIR Verification Suite: %s [%s] ===\n", r.SuiteName, overall)
	fmt.Fprintf(&sb, "Cases: %d | Records: %d total (%d passed, %d failed)\n\n",
		r.TotalCases, r.TotalRecords, r.PassedRecords, r.FailedRecords)

	for _, c := range r.Cases {
		status := "PASS"
		if c.Error != "" || c.FailedRecords > 0 {
			status = "FAIL"
		}
		fmt.Fprintf(&sb, "[%s] %s", status, c.Name)
		if c.RouteID != "" {
			fmt.Fprintf(&sb, " (route=%s)", c.RouteID)
		}
		if c.Table != "" {
			fmt.Fprintf(&sb, " [table=%s]", c.Table)
		}
		fmt.Fprintf(&sb, " -> %d/%d passed\n", c.PassedRecords, c.TotalRecords)

		for _, w := range c.SchemaWarnings {
			fmt.Fprintf(&sb, "  ! SCHEMA WARNING: %s\n", w.Message)
		}
		if c.Error != "" {
			fmt.Fprintf(&sb, "  x CASE ERROR: %s\n", c.Error)
		}
		for _, rec := range c.Records {
			if rec.Passed {
				continue
			}
			idLabel := fmt.Sprintf("#%d", rec.Index)
			if rec.RecordID != "" {
				idLabel = fmt.Sprintf("#%d (id=%s)", rec.Index, rec.RecordID)
			}
			fmt.Fprintf(&sb, "  x Record %s %s %s -> HTTP %d\n", idLabel, rec.Method, rec.URL, rec.StatusCode)
			for _, f := range rec.Failures {
				fmt.Fprintf(&sb, "      - [%s] %s\n", f.Check, f.Message)
			}
			for _, iss := range rec.ValidationIssues {
				if iss.Severity == validation.SeverityError {
					fmt.Fprintf(&sb, "      - [FHIR %s] %s: %s\n", iss.Code, iss.Path, iss.Message)
				}
			}
		}
	}
	return sb.String()
}
