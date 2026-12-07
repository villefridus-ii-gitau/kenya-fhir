// Package strictdecode decodes caller-supplied configuration documents
// (mappings, route packs, verification suites, HTTP control-plane bodies)
// so that misspelled keys fail loudly instead of being silently ignored.
//
// A typo such as "guid:" or "targte:" must never quietly change which guide
// validates a resource or drop a field mapping. Decoding is therefore strict
// (unknown fields are rejected), duplicate JSON keys are rejected, and errors
// carry a "did you mean" hint derived from the destination type.
package strictdecode

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/villefridus-ii-gitau/kenya-fhir/internal/suggest"
)

const maxInputBytes = 16 << 20

var (
	yamlUnknownField = regexp.MustCompile(`field (\S+) not found in type (\S+)`)
	jsonUnknownField = regexp.MustCompile(`unknown field "([^"]+)"`)
)

// JSON decodes exactly one JSON value from data into dst, rejecting unknown
// fields and duplicate object keys.
func JSON(data []byte, dst any) error {
	if err := checkDuplicateKeys(data); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return hintJSONError(err, dst)
	}
	if err := requireEOF(d); err != nil {
		return err
	}
	return nil
}

// Reader is JSON for a stream. The input is bounded so a hostile or broken
// caller cannot exhaust memory; the underlying reader's own limits (for
// example http.MaxBytesReader) still apply and their errors pass through.
func Reader(r io.Reader, dst any) error {
	data, err := io.ReadAll(io.LimitReader(r, maxInputBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxInputBytes {
		return errors.New("input too large")
	}
	return JSON(data, dst)
}

// YAML decodes exactly one YAML document from data into dst, rejecting
// unknown fields.
func YAML(data []byte, dst any) error {
	d := yaml.NewDecoder(bytes.NewReader(data))
	d.KnownFields(true)
	if err := d.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("expected a single YAML document")
		}
		return hintYAMLError(err, dst)
	}
	var extra any
	if err := d.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("expected a single YAML document")
		}
		return hintYAMLError(err, dst)
	}
	return nil
}

func requireEOF(d *json.Decoder) error {
	_, err := d.Token()
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err != nil {
		return err
	}
	return errors.New("expected a single JSON value")
}

// checkDuplicateKeys walks the JSON token stream and rejects any object that
// repeats a key, which encoding/json would otherwise silently overwrite.
func checkDuplicateKeys(data []byte) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if err := walkValue(d); err != nil {
		return err
	}
	return nil
}

func walkValue(d *json.Decoder) error {
	tok, err := d.Token()
	if err != nil {
		return err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := make(map[string]bool)
		for d.More() {
			keyTok, err := d.Token()
			if err != nil {
				return err
			}
			key, _ := keyTok.(string)
			if seen[key] {
				return fmt.Errorf("duplicate key %q in JSON object", key)
			}
			seen[key] = true
			if err := walkValue(d); err != nil {
				return err
			}
		}
		_, err := d.Token() // closing }
		return err
	case '[':
		for d.More() {
			if err := walkValue(d); err != nil {
				return err
			}
		}
		_, err := d.Token() // closing ]
		return err
	default:
		return fmt.Errorf("unexpected JSON delimiter %q", string(delim))
	}
}

func hintJSONError(err error, dst any) error {
	m := jsonUnknownField.FindStringSubmatch(err.Error())
	if m == nil {
		return err
	}
	return fmt.Errorf("%w%s", err, suggest.Hint(m[1], fieldNames(reflect.TypeOf(dst), "json")))
}

func hintYAMLError(err error, dst any) error {
	matches := yamlUnknownField.FindAllStringSubmatch(err.Error(), -1)
	if len(matches) == 0 {
		return err
	}
	names := fieldNamesByType(reflect.TypeOf(dst))
	var hints []string
	for _, m := range matches {
		typeName := m[2]
		if idx := strings.LastIndex(typeName, "."); idx >= 0 {
			typeName = typeName[idx+1:]
		}
		if hint := suggest.Hint(m[1], names[typeName]); hint != "" {
			hints = append(hints, hint)
		}
	}
	if len(hints) == 0 {
		return err
	}
	return fmt.Errorf("%w%s", err, strings.Join(hints, ""))
}

// fieldNames returns every struct field name reachable from t under the given
// tag ("json" or "yaml"), following pointers, slices, arrays and maps. The
// result is the candidate set for unknown-field suggestions.
func fieldNames(t reflect.Type, tag string) []string {
	byType := fieldNamesByTypeForTag(t, tag)
	seen := make(map[string]bool)
	var out []string
	for _, names := range byType {
		for _, n := range names {
			if !seen[n] {
				seen[n] = true
				out = append(out, n)
			}
		}
	}
	return out
}

func fieldNamesByType(t reflect.Type) map[string][]string {
	return fieldNamesByTypeForTag(t, "yaml")
}

func fieldNamesByTypeForTag(t reflect.Type, tag string) map[string][]string {
	out := map[string][]string{}
	var visit func(t reflect.Type)
	visit = func(t reflect.Type) {
		for t != nil && (t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array) {
			t = t.Elem()
		}
		if t == nil {
			return
		}
		switch t.Kind() {
		case reflect.Map:
			visit(t.Elem())
		case reflect.Struct:
			name := t.Name()
			if _, done := out[name]; done {
				return
			}
			out[name] = nil // guard recursive types before descending
			for i := 0; i < t.NumField(); i++ {
				f := t.Field(i)
				if !f.IsExported() {
					continue
				}
				fieldTag := f.Tag.Get(tag)
				fieldName := ""
				if fieldTag != "" {
					fieldName = strings.Split(fieldTag, ",")[0]
				}
				if fieldName == "-" {
					continue
				}
				if fieldName == "" {
					if tag == "yaml" {
						fieldName = strings.ToLower(f.Name)
					} else {
						fieldName = f.Name
					}
				}
				out[name] = append(out[name], fieldName)
				visit(f.Type)
			}
		}
	}
	visit(t)
	return out
}
