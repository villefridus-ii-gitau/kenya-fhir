package profiles

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// PackageLoadResult summarizes the outcome of loading and auditing a DHA FHIR NPM package.
type PackageLoadResult struct {
	Descriptor      *GuideDescriptor     `json:"descriptor"`
	LoadedProfiles  int                  `json:"loaded_profiles"`
	ResourceCount   int                  `json:"resource_count"`
	UpstreamIssues  []UpstreamIssue      `json:"upstream_issues"`
	VerifiedSHA256  string               `json:"verified_sha256"`
	ChecksumMatched bool                 `json:"checksum_matched"`
}

// ProfileChange describes a structural change between two versions of a FHIR profile.
type ProfileChange struct {
	Path        string `json:"path"`
	ChangeType  string `json:"change_type"` // ADDED_MANDATORY, REMOVED_ELEMENT, BINDING_CHANGED, CARDINALITY_TIGHTENED
	OldDetail   string `json:"old_detail,omitempty"`
	NewDetail   string `json:"new_detail,omitempty"`
	Breaking    bool   `json:"breaking"`
}

// PackageManager downloads, verifies, parses, and audits official DHA FHIR NPM packages (.tgz).
type PackageManager struct {
	Registry   *Registry
	CacheDir   string
	HTTPClient *http.Client
}

// NewPackageManager creates a PackageManager bound to a Registry and optional cache directory.
func NewPackageManager(reg *Registry, cacheDir string) *PackageManager {
	if reg == nil {
		reg = NewRegistry()
	}
	return &PackageManager{
		Registry: reg,
		CacheDir: cacheDir,
		HTTPClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

type rawPackageManifest struct {
	Name              string            `json:"name"`
	Version           string            `json:"version"`
	Title             string            `json:"title"`
	Canonical         string            `json:"canonical"`
	NotForPublication bool              `json:"notForPublication"`
	URL               string            `json:"url"`
	FHIRVersions      []string          `json:"fhirVersions"`
	Dependencies      map[string]string `json:"dependencies"`
	Jurisdiction      string            `json:"jurisdiction"`
}

type rawPackageIndex struct {
	Files []struct {
		Filename     string `json:"filename"`
		ResourceType string `json:"resourceType"`
		ID           string `json:"id"`
		URL          string `json:"url"`
		Kind         string `json:"kind"`
		Type         string `json:"type"`
	} `json:"files"`
}

type rawStructureDefinition struct {
	ResourceType   string `json:"resourceType"`
	ID             string `json:"id"`
	URL            string `json:"url"`
	Version        string `json:"version"`
	Title          string `json:"title"`
	Kind           string `json:"kind"`
	Type           string `json:"type"`
	BaseDefinition string `json:"baseDefinition"`
	Differential   struct {
		Element []rawElement `json:"element"`
	} `json:"differential"`
}

type rawElement struct {
	Path        string `json:"path"`
	SliceName   string `json:"sliceName"`
	Min         *int   `json:"min"`
	Max         string `json:"max"`
	MustSupport bool   `json:"mustSupport"`
	PatternURI  string `json:"patternUri"`
	FixedURI    string `json:"fixedUri"`
	FixedCode   string `json:"fixedCode"`
	Type        []struct {
		Code    string   `json:"code"`
		Profile []string `json:"profile"`
	} `json:"type"`
	Binding *struct {
		Strength string `json:"strength"`
		ValueSet string `json:"valueSet"`
	} `json:"binding"`
}

type rawIG struct {
	ResourceType string `json:"resourceType"`
	Status       string `json:"status"`
}

// FetchOfficialPackage downloads (or reads from cache) a DHA IG package.tgz, verifies its SHA-256
// if pinned on the descriptor, loads all StructureDefinitions, and audits upstream anomalies.
func (pm *PackageManager) FetchOfficialPackage(ctx context.Context, guide GuideID) (*PackageLoadResult, error) {
	desc, err := pm.Registry.ResolveGuide(string(guide))
	if err != nil {
		return nil, err
	}

	var raw []byte
	if pm.CacheDir != "" {
		cachePath := filepath.Join(pm.CacheDir, fmt.Sprintf("%s-%s.tgz", desc.ID, desc.Version))
		if data, readErr := os.ReadFile(cachePath); readErr == nil && len(data) > 0 {
			raw = data
		}
	}

	if len(raw) == 0 {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, desc.DownloadURL, nil)
		if err != nil {
			return nil, err
		}
		resp, err := pm.HTTPClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("failed fetching DHA package %s: %w", desc.DownloadURL, err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("unexpected HTTP status %d fetching %s", resp.StatusCode, desc.DownloadURL)
		}
		raw, err = io.ReadAll(resp.Body)
		if err != nil {
			return nil, err
		}
		if pm.CacheDir != "" {
			_ = os.MkdirAll(pm.CacheDir, 0o755)
			cachePath := filepath.Join(pm.CacheDir, fmt.Sprintf("%s-%s.tgz", desc.ID, desc.Version))
			_ = os.WriteFile(cachePath, raw, 0o644)
		}
	}

	return pm.LoadFromTarGz(desc.ID, bytes.NewReader(raw), desc.SHA256)
}

// LoadFromTarGz parses an HL7 FHIR NPM package.tgz stream, optionally verifies SHA-256,
// registers its StructureDefinitions, and records upstream issues without altering official resources.
func (pm *PackageManager) LoadFromTarGz(guide GuideID, r io.Reader, expectedSHA256 string) (*PackageLoadResult, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("reading package archive: %w", err)
	}
	sum := sha256.Sum256(raw)
	actualSHA := hex.EncodeToString(sum[:])
	checksumMatched := expectedSHA256 == "" || strings.EqualFold(expectedSHA256, actualSHA)
	if expectedSHA256 != "" && !checksumMatched {
		return nil, fmt.Errorf("package checksum mismatch for %s: expected %s, got %s", guide, expectedSHA256, actualSHA)
	}

	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("opening gzip archive: %w", err)
	}
	defer gz.Close()

	files := make(map[string][]byte)
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("reading tar entry: %w", err)
		}
		if hdr.Typeflag == tar.TypeReg {
			content, err := io.ReadAll(tr)
			if err != nil {
				return nil, err
			}
			clean := strings.TrimPrefix(hdr.Name, "./")
			files[clean] = content
		}
	}

	pkgBytes, ok := files["package/package.json"]
	if !ok {
		return nil, fmt.Errorf("missing package/package.json in archive")
	}
	var manifest rawPackageManifest
	if err := json.Unmarshal(pkgBytes, &manifest); err != nil {
		return nil, fmt.Errorf("parsing package.json: %w", err)
	}

	var issues []UpstreamIssue
	if manifest.NotForPublication || manifest.URL == "file:///ig/output" {
		issues = append(issues, UpstreamIssue{
			Guide:       guide,
			PackageName: manifest.Name,
			IssueType:   "CI_BUILD_ARTIFACT",
			Message:     fmt.Sprintf("package.json declares notForPublication=%v and url=%q", manifest.NotForPublication, manifest.URL),
		})
	}

	existing, _ := pm.Registry.ResolveGuide(string(guide))
	if existing != nil && existing.PackageName != "" && manifest.Name != existing.PackageName {
		issues = append(issues, UpstreamIssue{
			Guide:       guide,
			PackageName: manifest.Name,
			IssueType:   "PACKAGE_NAME_ALIAS_DRIFT",
			Message:     fmt.Sprintf("package.json name %q differs from expected %q", manifest.Name, existing.PackageName),
		})
	}

	igStatus := StatusActive
	if existing != nil {
		igStatus = existing.Status
	}

	var idx rawPackageIndex
	if idxBytes, hasIdx := files["package/.index.json"]; hasIdx {
		_ = json.Unmarshal(idxBytes, &idx)
	}

	loadedProfiles := 0
	for _, entry := range idx.Files {
		if entry.URL != "" && manifest.Canonical != "" && !strings.HasPrefix(entry.URL, manifest.Canonical) {
			issues = append(issues, UpstreamIssue{
				Guide:                   guide,
				PackageName:             manifest.Name,
				ResourceType:            entry.ResourceType,
				ResourceID:              entry.ID,
				ResourceURL:             entry.URL,
				ExpectedCanonicalPrefix: manifest.Canonical,
				IssueType:               "CANONICAL_URL_MISMATCH",
				Message:                 fmt.Sprintf("%s/%s canonical URL %q does not start with IG canonical %q", entry.ResourceType, entry.ID, entry.URL, manifest.Canonical),
			})
		}

		content, exists := files["package/"+entry.Filename]
		if !exists {
			continue
		}
		if entry.ResourceType == "ImplementationGuide" {
			var ig rawIG
			if json.Unmarshal(content, &ig) == nil && ig.Status != "" {
				igStatus = PublicationStatus(ig.Status)
			}
		}
		if entry.ResourceType == "StructureDefinition" {
			var sd rawStructureDefinition
			if json.Unmarshal(content, &sd) == nil && sd.ID != "" {
				prof := structureDefToProfile(guide, manifest.Version, &sd)
				pm.Registry.RegisterProfile(prof)
				loadedProfiles++
			}
		}
	}

	maturity := MaturityRelease
	if manifest.NotForPublication || manifest.URL == "file:///ig/output" {
		maturity = MaturityCIBuild
	}
	fhirVer := "4.0.1"
	if len(manifest.FHIRVersions) > 0 {
		fhirVer = manifest.FHIRVersions[0]
	}

	var aliases []string
	var downloadURL string
	if existing != nil {
		aliases = existing.Aliases
		downloadURL = existing.DownloadURL
	}

	desc := &GuideDescriptor{
		ID:                 guide,
		PackageName:        manifest.Name,
		Aliases:            aliases,
		Title:              manifest.Title,
		Version:            manifest.Version,
		FHIRVersion:        fhirVer,
		Status:             igStatus,
		BuildMaturity:      maturity,
		NotForPublication:  manifest.NotForPublication,
		ManifestURLField:   manifest.URL,
		CanonicalURL:       manifest.Canonical,
		DownloadURL:        downloadURL,
		SHA256:             actualSHA,
		Dependencies:       manifest.Dependencies,
		Jurisdiction:       manifest.Jurisdiction,
		ExpectedMismatches: countMismatches(issues),
	}
	pm.Registry.RegisterGuide(desc)
	pm.Registry.RecordIssues(guide, issues)

	return &PackageLoadResult{
		Descriptor:      desc,
		LoadedProfiles:  loadedProfiles,
		ResourceCount:   len(idx.Files),
		UpstreamIssues:  issues,
		VerifiedSHA256:  actualSHA,
		ChecksumMatched: checksumMatched,
	}, nil
}

func countMismatches(issues []UpstreamIssue) int {
	n := 0
	for _, iss := range issues {
		if iss.IssueType == "CANONICAL_URL_MISMATCH" {
			n++
		}
	}
	return n
}

func structureDefToProfile(guide GuideID, version string, sd *rawStructureDefinition) *ProfileDefinition {
	elements := make(map[string]ElementConstraint)
	slices := make(map[string]map[string]SliceDefinition)

	var currentSlicePath string
	var currentSliceName string

	for _, el := range sd.Differential.Element {
		if el.SliceName != "" {
			currentSlicePath = el.Path
			currentSliceName = el.SliceName
			if _, ok := slices[el.Path]; !ok {
				slices[el.Path] = make(map[string]SliceDefinition)
			}
			minVal := 0
			if el.Min != nil {
				minVal = *el.Min
			}
			slices[el.Path][el.SliceName] = SliceDefinition{
				Name:              el.SliceName,
				DiscriminatorPath: "system",
				Min:               minVal,
				Max:               el.Max,
			}
			continue
		}

		// Attach patternUri to the active slice if it defines .system or .url
		if currentSliceName != "" && strings.HasPrefix(el.Path, currentSlicePath+".") && el.PatternURI != "" {
			s := slices[currentSlicePath][currentSliceName]
			if strings.HasSuffix(el.Path, ".system") {
				s.FixedSystem = el.PatternURI
				s.DiscriminatorPath = "system"
			} else if strings.HasSuffix(el.Path, ".url") {
				s.ExtensionURL = el.PatternURI
				s.DiscriminatorPath = "url"
			}
			slices[currentSlicePath][currentSliceName] = s
			continue
		}

		if !strings.HasPrefix(el.Path, currentSlicePath+".") {
			currentSlicePath = ""
			currentSliceName = ""
		}

		c := elements[el.Path]
		c.Path = el.Path
		if el.Min != nil {
			c.Min = *el.Min
		}
		if el.Max != "" {
			c.Max = el.Max
		}
		c.MustSupport = c.MustSupport || el.MustSupport
		if el.FixedURI != "" {
			c.FixedURI = el.FixedURI
		}
		if el.FixedCode != "" {
			c.FixedCode = el.FixedCode
		}
		for _, t := range el.Type {
			if t.Code != "" {
				c.Types = append(c.Types, t.Code)
			}
		}
		if el.Binding != nil {
			c.BindingStrength = el.Binding.Strength
			c.BindingValueSet = el.Binding.ValueSet
		}
		elements[el.Path] = c
	}

	for path, sliceMap := range slices {
		c := elements[path]
		c.Path = path
		c.Slices = sliceMap
		elements[path] = c
	}

	return &ProfileDefinition{
		ID:             sd.ID,
		Guide:          guide,
		Version:        version,
		ResourceType:   sd.Type,
		CanonicalURL:   sd.URL,
		Title:          sd.Title,
		Kind:           sd.Kind,
		BaseDefinition: sd.BaseDefinition,
		Elements:       elements,
		Slices:         slices,
	}
}

// DiffProfiles compares an old and new ProfileDefinition to detect breaking changes on guide upgrade.
func DiffProfiles(oldProf, newProf *ProfileDefinition) []ProfileChange {
	var changes []ProfileChange
	for path, newEl := range newProf.Elements {
		oldEl, existed := oldProf.Elements[path]
		if !existed {
			if newEl.Min > 0 {
				changes = append(changes, ProfileChange{
					Path:       path,
					ChangeType: "ADDED_MANDATORY",
					NewDetail:  fmt.Sprintf("min=%d max=%s", newEl.Min, newEl.Max),
					Breaking:   true,
				})
			}
			continue
		}
		if newEl.Min > oldEl.Min {
			changes = append(changes, ProfileChange{
				Path:       path,
				ChangeType: "CARDINALITY_TIGHTENED",
				OldDetail:  fmt.Sprintf("min=%d", oldEl.Min),
				NewDetail:  fmt.Sprintf("min=%d", newEl.Min),
				Breaking:   true,
			})
		}
		if newEl.BindingValueSet != oldEl.BindingValueSet && newEl.BindingValueSet != "" {
			changes = append(changes, ProfileChange{
				Path:       path,
				ChangeType: "BINDING_CHANGED",
				OldDetail:  oldEl.BindingValueSet,
				NewDetail:  newEl.BindingValueSet,
				Breaking:   true,
			})
		}
	}
	for path, oldEl := range oldProf.Elements {
		if _, exists := newProf.Elements[path]; !exists {
			changes = append(changes, ProfileChange{
				Path:       path,
				ChangeType: "REMOVED_ELEMENT",
				OldDetail:  fmt.Sprintf("min=%d", oldEl.Min),
				Breaking:   false,
			})
		}
	}
	return changes
}
