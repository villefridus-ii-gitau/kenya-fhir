// Package verify executes database-backed API verification suites against
// predefined or custom Kenya FHIR routes, checking source table schemas,
// sending HTTP API requests, validating FHIR outputs against expected
// assertions, and reporting clear, actionable error messages.
package verify

import (
	"fmt"
	"strings"

	"github.com/villefridus-ii-gitau/kenya-fhir/internal/limits"
	"github.com/villefridus-ii-gitau/kenya-fhir/internal/strictdecode"
)

// DatabaseConfig configures a Mode B database or file source for a VerifySuite.
type DatabaseConfig struct {
	Dialect    string `yaml:"dialect,omitempty" json:"dialect,omitempty"` // sqlite, postgres, mysql, sqlserver, oracle
	DSN        string `yaml:"dsn,omitempty" json:"dsn,omitempty"`         // database connection string
	SchemaName string `yaml:"schema_name,omitempty" json:"schema_name,omitempty"`
	DataFile   string `yaml:"data_file,omitempty" json:"data_file,omitempty"` // optional CSV or JSON file path
}

// Expectation defines assertions evaluated against each HTTP API response.
type Expectation struct {
	StatusCode         int               `yaml:"status_code,omitempty" json:"status_code,omitempty"`
	FHIRValid          *bool             `yaml:"fhir_valid,omitempty" json:"fhir_valid,omitempty"`
	ResourceType       string            `yaml:"resource_type,omitempty" json:"resource_type,omitempty"`
	ProfileURL         string            `yaml:"profile_url,omitempty" json:"profile_url,omitempty"`
	RequiredPaths      []string          `yaml:"required_paths,omitempty" json:"required_paths,omitempty"`
	Equals             map[string]any    `yaml:"equals,omitempty" json:"equals,omitempty"`
	Contains           map[string]string `yaml:"contains,omitempty" json:"contains,omitempty"`
	ExpectedErrorCodes []string          `yaml:"expected_error_codes,omitempty" json:"expected_error_codes,omitempty"`
	RoundTrip          bool              `yaml:"round_trip,omitempty" json:"round_trip,omitempty"`
	ReverseRouteID     string            `yaml:"reverse_route_id,omitempty" json:"reverse_route_id,omitempty"`
}

// TestCase defines one verification scenario targeting a predefined route ID or HTTP path.
type TestCase struct {
	Name    string           `yaml:"name" json:"name"`
	RouteID string           `yaml:"route_id,omitempty" json:"route_id,omitempty"`
	Method  string           `yaml:"method,omitempty" json:"method,omitempty"`
	Path    string           `yaml:"path,omitempty" json:"path,omitempty"`
	Table   string           `yaml:"table,omitempty" json:"table,omitempty"`
	Filters map[string]any   `yaml:"filters,omitempty" json:"filters,omitempty"`
	OrderBy string           `yaml:"order_by,omitempty" json:"order_by,omitempty"`
	Limit   int              `yaml:"limit,omitempty" json:"limit,omitempty"`
	Records []map[string]any `yaml:"records,omitempty" json:"records,omitempty"`
	Expect  Expectation      `yaml:"expect,omitempty" json:"expect,omitempty"`
}

// VerifySuite groups a source database/file configuration with one or more TestCases.
type VerifySuite struct {
	Name        string          `yaml:"name" json:"name"`
	Description string          `yaml:"description,omitempty" json:"description,omitempty"`
	Database    *DatabaseConfig `yaml:"database,omitempty" json:"database,omitempty"`
	Cases       []TestCase      `yaml:"cases" json:"cases"`
}

// ParseSuite parses a VerifySuite from YAML or JSON bytes.
func ParseSuite(data []byte) (*VerifySuite, error) {
	trimmed := strings.TrimSpace(string(data))
	var suite VerifySuite
	if strings.HasPrefix(trimmed, "{") {
		if err := strictdecode.JSON(data, &suite); err != nil {
			return nil, fmt.Errorf("parsing JSON verify suite: %w", err)
		}
	} else {
		if err := strictdecode.YAML(data, &suite); err != nil {
			return nil, fmt.Errorf("parsing YAML verify suite: %w", err)
		}
	}
	if len(suite.Cases) == 0 {
		return nil, fmt.Errorf("verify suite %q must define at least one test case", suite.Name)
	}
	return &suite, nil
}

// LoadSuiteFile reads and parses a YAML or JSON VerifySuite from disk.
func LoadSuiteFile(path string) (*VerifySuite, error) {
	raw, err := limits.ReadFileBounded(path, limits.MaxConfigFileBytes)
	if err != nil {
		return nil, fmt.Errorf("reading verify suite %q: %w", path, err)
	}
	return ParseSuite(raw)
}
