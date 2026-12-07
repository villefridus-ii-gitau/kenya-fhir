// Package jsonutil decodes FHIR data without rounding JSON numbers.
package jsonutil

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/villefridus-ii-gitau/kenya-fhir/internal/strictdecode"
)

// maxPayloadBytes bounds buffered payload decoding (records, FHIR
// resources). HTTP request bodies are capped tighter at the server layer.
const maxPayloadBytes = 16 << 20

// Decode reads one JSON value and preserves the spelling of numbers in
// interface values. Duplicate object keys are rejected: encoding/json would
// otherwise silently keep the last value, so {"g":"male","g":"female"}
// could transform with the wrong code and no error.
func Decode(r io.Reader, dst any) error {
	data, err := io.ReadAll(io.LimitReader(r, maxPayloadBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxPayloadBytes {
		return fmt.Errorf("JSON input exceeds %d bytes", maxPayloadBytes)
	}
	if err := strictdecode.CheckDuplicateKeys(data); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if err := d.Decode(dst); err != nil {
		return err
	}
	_, err = d.Token()
	if err == io.EOF {
		return nil
	}
	if err != nil {
		return err
	}
	return errors.New("expected a single JSON value")
}

// Unmarshal decodes one JSON value from memory.
func Unmarshal(data []byte, dst any) error { return Decode(bytes.NewReader(data), dst) }

// ExceedsDepth reports whether valid JSON exceeds the permitted object and
// array nesting, counting the outermost container as depth one.
func ExceedsDepth(data []byte, maxDepth int) bool {
	depth := 0
	inString, escaped := false, false
	for _, c := range data {
		if inString {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{', '[':
			depth++
			if depth > maxDepth {
				return true
			}
		case '}', ']':
			depth--
		}
	}
	return false
}
