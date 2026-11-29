// Package jsonutil decodes FHIR data without rounding JSON numbers.
package jsonutil

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

// Decode reads one JSON value and preserves the spelling of numbers in interface values.
func Decode(r io.Reader, dst any) error {
	d := json.NewDecoder(r)
	d.UseNumber()
	if err := d.Decode(dst); err != nil {
		return err
	}
	_, err := d.Token()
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
