// Package limits defines shared bounds applied to caller-controlled data.
package limits

import (
	"fmt"
	"io"
	"os"
)

// MaxJSONDepth bounds recursion while walking decoded JSON/FHIR values.
// A request body capped at a few megabytes can still contain tens of thousands
// of nested objects; walking those without a limit can exhaust the stack.
// Real FHIR resources are only a handful of levels deep.
const MaxJSONDepth = 64

// MaxConfigFileBytes bounds mapping, route-pack and suite files read from
// disk. Files that are not regular files (FIFOs, devices, symlinks escaping
// the intended directory) are rejected by callers before reading.
const MaxConfigFileBytes = 4 << 20

// ReadBounded reads r fully, failing if it exceeds max bytes.
func ReadBounded(r io.Reader, max int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("input exceeds %d bytes", max)
	}
	return data, nil
}

// ReadFileBounded reads a regular file with a size bound instead of the
// unbounded os.ReadFile (which would block forever on a FIFO).
func ReadFileBounded(path string, max int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%q is not a regular file", path)
	}
	if info.Size() > max {
		return nil, fmt.Errorf("%q exceeds %d bytes", path, max)
	}
	return ReadBounded(f, max)
}
