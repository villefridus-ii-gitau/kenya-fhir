package profiles

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

//go:embed dependency-lock.json
var dependencyLock []byte

type dependency struct {
	SHA256       string   `json:"sha256"`
	Dependencies []string `json:"dependencies"`
}

var lockedDependencies = sync.OnceValue(func() map[string]dependency {
	var lock map[string]dependency
	if err := json.Unmarshal(dependencyLock, &lock); err != nil {
		panic(err)
	}
	return lock
})

// CheckDependencies confirms that the package cache was prepared for this guide.
// The cache is an operator-owned, read-only input at validation time.
func CheckDependencies(cache string, guide *GuideDescriptor) error {
	if guide == nil {
		return fmt.Errorf("guide descriptor is nil; pass a descriptor from ResolveGuide")
	}
	pending := []string{"hl7.fhir.r4.core#4.0.1"}
	for name, version := range guide.Dependencies {
		pending = append(pending, name+"#"+version)
	}
	seen := make(map[string]bool)
	for len(pending) != 0 {
		id := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if seen[id] {
			continue
		}
		seen[id] = true
		pkg, ok := lockedDependencies()[id]
		if !ok {
			return fmt.Errorf("dependency %q has no pinned release", id)
		}
		digest, err := os.ReadFile(filepath.Join(cache, id, ".kenya-fhir-sha256"))
		if err != nil || strings.TrimSpace(string(digest)) != pkg.SHA256 {
			return fmt.Errorf("prepare the pinned dependency %s in the FHIR package cache", id)
		}
		if _, err := os.Stat(filepath.Join(cache, id, "package", "package.json")); err != nil {
			return fmt.Errorf("incomplete cached package %s", id)
		}
		pending = append(pending, pkg.Dependencies...)
	}
	return nil
}
