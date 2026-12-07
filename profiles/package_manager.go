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
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// PackageLoadResult summarizes the outcome of loading and auditing a DHA FHIR NPM package.
type PackageLoadResult struct {
	Descriptor      *GuideDescriptor `json:"descriptor"`
	LoadedProfiles  int              `json:"loaded_profiles"`
	ResourceCount   int              `json:"resource_count"`
	UpstreamIssues  []UpstreamIssue  `json:"upstream_issues"`
	VerifiedSHA256  string           `json:"verified_sha256"`
	ChecksumMatched bool             `json:"checksum_matched"`
}

// ProfileChange describes a structural change between two versions of a FHIR profile.
type ProfileChange struct {
	Path       string `json:"path"`
	ChangeType string `json:"change_type"` // ADDED_MANDATORY, REMOVED_ELEMENT, BINDING_CHANGED, CARDINALITY_TIGHTENED
	OldDetail  string `json:"old_detail,omitempty"`
	NewDetail  string `json:"new_detail,omitempty"`
	Breaking   bool   `json:"breaking"`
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

// requireSecureDownloadURL prevents fetching guide archives over plaintext
// HTTP. Operator-supplied localhost test endpoints remain possible.
func requireSecureDownloadURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(raw, "#") {
		return fmt.Errorf("invalid package download URL")
	}
	if u.Scheme == "https" {
		return nil
	}
	ip, _ := netip.ParseAddr(u.Hostname())
	if u.Scheme == "http" && (ip.IsLoopback() || u.Hostname() == "localhost") {
		return nil
	}
	return fmt.Errorf("package download requires HTTPS: %q", raw)
}

// downloadClient applies the package transport policy even to redirects made
// by a caller-supplied HTTP client. The shared client's settings stay intact.
func (pm *PackageManager) downloadClient() *http.Client {
	client := http.Client{Timeout: 30 * time.Second}
	if pm != nil && pm.HTTPClient != nil {
		client = *pm.HTTPClient
	}
	checkRedirect := client.CheckRedirect
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return fmt.Errorf("too many package download redirects")
		}
		if err := requireSecureDownloadURL(req.URL.String()); err != nil {
			return err
		}
		if req.URL.Scheme != "https" && via[len(via)-1].URL.Scheme == "https" {
			return fmt.Errorf("package download redirect must use HTTPS")
		}
		if checkRedirect != nil {
			return checkRedirect(req, via)
		}
		return nil
	}
	return &client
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
	Path             string `json:"path"`
	SliceName        string `json:"sliceName"`
	Min              *int   `json:"min"`
	Max              string `json:"max"`
	MustSupport      bool   `json:"mustSupport"`
	FixedCanonical   string `json:"fixedCanonical"`
	PatternCanonical string `json:"patternCanonical"`
	PatternURI       string `json:"patternUri"`
	FixedURI         string `json:"fixedUri"`
	FixedCode        string `json:"fixedCode"`
	Type             []struct {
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
	if pm == nil {
		return nil, fmt.Errorf("package manager is not initialized; use NewPackageManager")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if pm.Registry == nil {
		pm.Registry = emptyRegistry()
	}
	desc, err := pm.Registry.ResolveGuide(string(guide))
	if err != nil {
		return nil, err
	}
	if err := requireSecureDownloadURL(desc.DownloadURL); err != nil {
		return nil, err
	}

	if !filepath.IsLocal(string(desc.ID)) || filepath.Base(string(desc.ID)) != string(desc.ID) || filepath.Base(desc.Version) != desc.Version {
		return nil, fmt.Errorf("invalid package cache name")
	}
	cachePath := filepath.Join(pm.CacheDir, fmt.Sprintf("%s-%s.tgz", desc.ID, desc.Version))
	if pm.CacheDir != "" {
		if file, openErr := os.Open(cachePath); openErr == nil {
			result, err := pm.LoadFromTarGz(desc.ID, file, desc.SHA256)
			file.Close()
			if err == nil {
				return result, nil
			}
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, desc.DownloadURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := pm.downloadClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed fetching DHA package %s: %w", desc.DownloadURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected HTTP status %d fetching %s", resp.StatusCode, desc.DownloadURL)
	}
	raw, err := readLimited(resp.Body, maxArchiveSize)
	if err != nil {
		return nil, err
	}
	result, err := pm.loadArchive(desc.ID, raw, desc.SHA256)
	if err != nil || pm.CacheDir == "" {
		return result, err
	}
	if err := os.MkdirAll(pm.CacheDir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(pm.CacheDir, ".package-*.tgz")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	closeErr := f.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if err := os.Rename(f.Name(), cachePath); err != nil {
		return nil, err
	}
	return result, nil
}

// LoadFromTarGz parses an HL7 FHIR NPM package.tgz stream, optionally verifies SHA-256,
// registers its StructureDefinitions, and records upstream issues without altering official resources.
func (pm *PackageManager) LoadFromTarGz(guide GuideID, r io.Reader, expectedSHA256 string) (*PackageLoadResult, error) {
	if pm == nil {
		return nil, fmt.Errorf("package manager is not initialized; use NewPackageManager")
	}
	if r == nil {
		return nil, fmt.Errorf("package archive reader is nil")
	}
	raw, err := readLimited(r, maxArchiveSize)
	if err != nil {
		return nil, fmt.Errorf("reading package archive: %w", err)
	}
	return pm.loadArchive(guide, raw, expectedSHA256)
}

const maxArchiveSize = 16 << 20
const maxExpandedSize = 96 << 20

func readLimited(r io.Reader, n int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, n+1))
	if int64(len(data)) > n {
		return nil, fmt.Errorf("FHIR package exceeds %d bytes", n)
	}
	return data, err
}

func (pm *PackageManager) loadArchive(guide GuideID, raw []byte, expectedSHA256 string) (*PackageLoadResult, error) {
	if pm == nil {
		return nil, fmt.Errorf("package manager is not initialized; use NewPackageManager")
	}
	if pm.Registry == nil {
		pm.Registry = emptyRegistry()
	}
	sum := sha256.Sum256(raw)
	actualSHA := hex.EncodeToString(sum[:])
	checksumMatched := strings.EqualFold(expectedSHA256, actualSHA)
	if expectedSHA256 != "" && !checksumMatched {
		return nil, fmt.Errorf("package checksum mismatch for %s: expected %s, got %s", guide, expectedSHA256, actualSHA)
	}

	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("opening gzip archive: %w", err)
	}
	defer gz.Close()

	files := make(map[string][]byte)
	expanded := &io.LimitedReader{R: gz, N: maxExpandedSize + 1}
	tr := tar.NewReader(expanded)
	for count := 0; ; count++ {
		if count > 10000 {
			return nil, fmt.Errorf("too many FHIR package entries")
		}
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("reading tar entry: %w", err)
		}
		if hdr.Size < 0 || hdr.Size > 8<<20 {
			return nil, fmt.Errorf("FHIR package entry too large")
		}
		if hdr.Typeflag == tar.TypeReg {
			clean := strings.TrimPrefix(hdr.Name, "./")
			if !strings.HasPrefix(clean, "package/") || !strings.HasSuffix(clean, ".json") {
				continue
			}
			if _, duplicate := files[clean]; duplicate {
				return nil, fmt.Errorf("duplicate package entry %q", clean)
			}
			content, err := io.ReadAll(tr)
			if err != nil {
				return nil, err
			}
			files[clean] = content
		}
	}

	// Consume the gzip trailer and enforce the limit even on trailing members.
	if _, err := io.Copy(io.Discard, expanded); err != nil {
		return nil, err
	}
	if expanded.N == 0 {
		return nil, fmt.Errorf("expanded FHIR package exceeds size limit")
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
	if err := json.Unmarshal(files["package/.index.json"], &idx); err != nil {
		return nil, fmt.Errorf("invalid package index: %w", err)
	}
	if manifest.Name == "" || manifest.Version == "" || manifest.Canonical == "" || len(idx.Files) == 0 {
		return nil, fmt.Errorf("incomplete FHIR package manifest or index")
	}
	if len(manifest.FHIRVersions) > 0 && manifest.FHIRVersions[0] != "4.0.1" {
		return nil, fmt.Errorf("expected FHIR R4 4.0.1 package")
	}
	var definitions []*ProfileDefinition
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
			return nil, fmt.Errorf("missing indexed package file %q", entry.Filename)
		}
		if entry.ResourceType == "ImplementationGuide" {
			var ig rawIG
			if json.Unmarshal(content, &ig) == nil && ig.Status != "" {
				igStatus = PublicationStatus(ig.Status)
			}
		}
		if entry.ResourceType == "StructureDefinition" {
			var sd rawStructureDefinition
			if err := json.Unmarshal(content, &sd); err != nil || sd.ID == "" || sd.URL == "" || sd.Type == "" || sd.ResourceType != "StructureDefinition" {
				return nil, fmt.Errorf("invalid StructureDefinition in %q", entry.Filename)
			}
			definitions = append(definitions, structureDefToProfile(guide, manifest.Version, &sd))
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
	reg := pm.Registry
	reg.mu.Lock()
	reg.ensureMaps()
	for _, old := range reg.byGuide[guide] {
		delete(reg.profiles, canonicalKey{guide, old.CanonicalURL})
	}
	reg.byGuide[guide] = make(map[string]*ProfileDefinition, len(definitions))
	reg.registerGuide(desc)
	for _, p := range definitions {
		reg.registerProfile(p)
	}
	reg.issues[guide] = append([]UpstreamIssue(nil), issues...)
	reg.archives[guide] = &Archive{data: raw}
	reg.mu.Unlock()

	return &PackageLoadResult{
		Descriptor:      desc,
		LoadedProfiles:  len(definitions),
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
	if sd.Version != "" {
		version = sd.Version
	}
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
			var extensionURL string
			for _, t := range el.Type {
				if t.Code == "Extension" && len(t.Profile) > 0 {
					extensionURL = t.Profile[0]
				}
			}
			slices[el.Path][el.SliceName] = SliceDefinition{
				ExtensionURL:      extensionURL,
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

		if currentSliceName != "" && strings.HasPrefix(el.Path, currentSlicePath+".") {
			continue
		}
		if !strings.HasPrefix(el.Path, currentSlicePath+".") {
			currentSlicePath = ""
			currentSliceName = ""
		}

		c := elements[el.Path]
		c.Path = el.Path
		c.DeclaredCanonical = el.FixedCanonical
		if c.DeclaredCanonical == "" {
			c.DeclaredCanonical = el.PatternCanonical
		}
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

	extensions := make(map[string]string)
	for name, slice := range slices[sd.Type+".extension"] {
		if slice.ExtensionURL != "" {
			extensions[name] = slice.ExtensionURL
		}
	}
	return &ProfileDefinition{
		Extensions:     extensions,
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
	if oldProf == nil || newProf == nil {
		return nil
	}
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
