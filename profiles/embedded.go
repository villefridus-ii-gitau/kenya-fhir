package profiles

import (
	"embed"
	"fmt"
	"strings"
	"sync"

	"github.com/villefridus-ii-gitau/kenya-fhir/internal/suggest"
)

//go:embed packages/*.tgz
var packageFiles embed.FS

// embeddedGuideAliases maps lower-cased guide IDs, package names and
// aliases to the embedded archive file stem. It mirrors the descriptors in
// loadEmbedded and exists so EmbeddedPackage can resolve aliases without
// re-entering the registry constructor.
var embeddedGuideAliases = map[string]GuideID{
	"core": GuideCore, "ke.fhir.core": GuideCore, "kenya-core": GuideCore, "fhir.kenyacore": GuideCore,
	"eclaims": GuideEClaims, "ke.fhir.eclaims": GuideEClaims, "fhir.kenyaclaimsig": GuideEClaims, "claims": GuideEClaims,
	"kps": GuideKPS, "ke.fhir.patient-summary": GuideKPS, "ke.fhir.kps": GuideKPS, "patient-summary": GuideKPS,
	"erx": GuideERx, "ke.fhir.eprescription": GuideERx, "ke.fhir.erx": GuideERx, "eprescription": GuideERx,
	"ems": GuideEMS, "fhir.kenyaemergencyig": GuideEMS, "ke.fhir.ems": GuideEMS, "kenya-emergency": GuideEMS,
	"nccp": GuideNCCP, "ke.fhir.nccp": GuideNCCP, "kenya-nccp": GuideNCCP, "nccp-oncology": GuideNCCP,
}

// EmbeddedPackage returns an independent copy of a published DHA archive.
// The guide may be given as an ID, package name or alias (any casing).
func EmbeddedPackage(guide GuideID) ([]byte, error) {
	key := strings.ToLower(strings.TrimSpace(string(guide)))
	id, ok := embeddedGuideAliases[key]
	if !ok {
		candidates := make([]string, 0, len(embeddedGuideAliases))
		for name := range embeddedGuideAliases {
			candidates = append(candidates, name)
		}
		return nil, fmt.Errorf("unknown guide %q for embedded package%s", guide, suggest.Hint(key, candidates))
	}
	return packageFiles.ReadFile("packages/" + string(id) + ".tgz")
}

// loadEmbedded populates the Registry with verified metadata and core profile definitions
// inspected from the six official Digital Health Agency (DHA) Kenya FHIR R4 packages.
var publishedRegistry = sync.OnceValue(func() *Registry {
	r := emptyRegistry()
	guides := []*GuideDescriptor{
		{
			ID:                GuideCore,
			PackageName:       "ke.fhir.core",
			Aliases:           []string{"kenya-core", "fhir.kenyaCore"},
			Title:             "Kenya Core Implementation Guide",
			Version:           "1.0.0",
			FHIRVersion:       "4.0.1",
			Status:            StatusActive,
			BuildMaturity:     MaturityCIBuild,
			NotForPublication: true,
			ManifestURLField:  "file:///ig/output",
			CanonicalURL:      "https://fhir.dha.go.ke/core",
			DownloadURL:       "https://fhir.dha.go.ke/ig/core/package.tgz",
			SHA256:            "59a7d93f5b7691e31d27d8af62ba029fff40083e4b5c1e518ae7c76d630dedd9",
			Dependencies: map[string]string{
				"hl7.fhir.r4.core":          "4.0.1",
				"hl7.terminology.r4":        "7.4.0",
				"hl7.fhir.uv.extensions.r4": "5.3.0",
				"hl7.fhir.uv.ips":           "1.1.0",
			},
			Jurisdiction:       "urn:iso:std:iso:3166#KE",
			ExpectedMismatches: 93,
		},
		{
			ID:                GuideEClaims,
			PackageName:       "ke.fhir.eclaims",
			Aliases:           []string{"fhir.kenyaClaimsIG", "claims"},
			Title:             "Kenya eClaims Implementation Guide",
			Version:           "0.1.0",
			FHIRVersion:       "4.0.1",
			Status:            StatusDraft,
			BuildMaturity:     MaturityCIBuild,
			NotForPublication: true,
			ManifestURLField:  "file:///ig/output",
			CanonicalURL:      "https://fhir.dha.go.ke/claims",
			DownloadURL:       "https://fhir.dha.go.ke/ig/eclaims/package.tgz",
			SHA256:            "a8b8fd77c3495497483fb929d0751a868dcfd5c53e971b17ae31de543de3f63d",
			Dependencies: map[string]string{
				"hl7.fhir.r4.core":          "4.0.1",
				"hl7.fhir.uv.extensions.r4": "5.3.0",
				"hl7.terminology.r4":        "7.1.0",
			},
			Jurisdiction:       "urn:iso:std:iso:3166#KE",
			ExpectedMismatches: 93,
		},
		{
			ID:                GuideKPS,
			PackageName:       "ke.fhir.patient-summary",
			Aliases:           []string{"ke.fhir.kps", "patient-summary"},
			Title:             "Kenya Patient Summary Implementation Guide",
			Version:           "0.1.0",
			FHIRVersion:       "4.0.1",
			Status:            StatusDraft,
			BuildMaturity:     MaturityCIBuild,
			NotForPublication: true,
			ManifestURLField:  "file:///ig/output",
			CanonicalURL:      "https://fhir.dha.go.ke/kps",
			DownloadURL:       "https://fhir.dha.go.ke/ig/kps/package.tgz",
			SHA256:            "efd4df109811c087a41f520ac2af7e330f2d926389e21e9675a6f2f47f344439",
			Dependencies: map[string]string{
				"hl7.fhir.r4.core":          "4.0.1",
				"hl7.terminology.r4":        "7.3.0",
				"hl7.fhir.uv.extensions.r4": "5.3.0",
				"hl7.fhir.uv.ips":           "2.0.0",
			},
			Jurisdiction:       "urn:iso:std:iso:3166#KE",
			ExpectedMismatches: 379,
		},
		{
			ID:                GuideERx,
			PackageName:       "ke.fhir.eprescription",
			Aliases:           []string{"ke.fhir.erx", "eprescription"},
			Title:             "Kenya ePrescription Implementation Guide",
			Version:           "0.1.0",
			FHIRVersion:       "4.0.1",
			Status:            StatusDraft,
			BuildMaturity:     MaturityCIBuild,
			NotForPublication: true,
			ManifestURLField:  "file:///ig/output",
			CanonicalURL:      "https://fhir.dha.go.ke/erx",
			DownloadURL:       "https://fhir.dha.go.ke/ig/erx/package.tgz",
			SHA256:            "3380655c230ef6ea183d3717e0cafd49eccdbcf26c3494d7ebb72671d5894f4b",
			Dependencies: map[string]string{
				"hl7.fhir.r4.core":          "4.0.1",
				"hl7.terminology.r4":        "7.3.0",
				"hl7.fhir.uv.extensions.r4": "5.3.0",
			},
			Jurisdiction:       "urn:iso:std:iso:3166#KE",
			ExpectedMismatches: 54,
		},
		{
			ID:                GuideEMS,
			PackageName:       "fhir.kenyaEmergencyIG",
			Aliases:           []string{"ke.fhir.ems", "kenya-emergency"},
			Title:             "Kenya Emergency FHIR Implementation Guide",
			Version:           "1.0.0",
			FHIRVersion:       "4.0.1",
			Status:            StatusActive,
			BuildMaturity:     MaturityCIBuild,
			NotForPublication: true,
			ManifestURLField:  "file:///ig/output",
			CanonicalURL:      "https://fhir.dha.go.ke/ems",
			DownloadURL:       "https://fhir.dha.go.ke/ig/ems/package.tgz",
			SHA256:            "d42d03755ae70d6ff75859a55d0a6a2e394d5f09bdb22d82b59595db2700d96d",
			Dependencies: map[string]string{
				"hl7.fhir.r4.core":          "4.0.1",
				"hl7.terminology.r4":        "7.5.0",
				"hl7.fhir.uv.extensions.r4": "5.4.0",
			},
			Jurisdiction:       "urn:iso:std:iso:3166#KE",
			ExpectedMismatches: 2,
		},
		{
			ID:                GuideNCCP,
			PackageName:       "ke.fhir.nccp",
			Aliases:           []string{"kenya-nccp", "nccp-oncology"},
			Title:             "Kenya National Cancer Control Programme (NCCP) Implementation Guide",
			Version:           "1.0.0",
			FHIRVersion:       "4.0.1",
			Status:            StatusActive,
			BuildMaturity:     MaturityCIBuild,
			NotForPublication: true,
			ManifestURLField:  "file:///ig/output",
			CanonicalURL:      "https://fhir.dha.go.ke/nccp",
			DownloadURL:       "https://fhir.dha.go.ke/ig/nccp/package.tgz",
			SHA256:            "0939d9691a94efdd75a2b486407b66c262f862067b3df4e054a4d1ccc63c137c",
			Dependencies: map[string]string{
				"hl7.fhir.r4.core":          "4.0.1",
				"hl7.terminology.r4":        "7.3.0",
				"hl7.fhir.uv.extensions.r4": "5.3.0",
			},
			Jurisdiction:       "urn:iso:std:iso:3166#KE",
			ExpectedMismatches: 126,
		},
	}

	for _, g := range guides {
		r.RegisterGuide(g)
		if g.NotForPublication || g.ManifestURLField == "file:///ig/output" {
			r.RecordIssues(g.ID, []UpstreamIssue{
				{
					Guide:       g.ID,
					PackageName: g.PackageName,
					IssueType:   "CI_BUILD_ARTIFACT",
					Message:     "Official package.json sets notForPublication=true and url=file:///ig/output; treat as CI/dev build artifact",
				},
			})
		}
	}

	for _, g := range guides {
		raw, err := EmbeddedPackage(g.ID)
		if err != nil {
			panic(err)
		}
		// These files are build inputs. Refuse to use a damaged embedded package.
		pm := &PackageManager{Registry: r}
		if _, err = pm.loadArchive(g.ID, raw, g.SHA256); err != nil {
			panic(err)
		}
		r.archives[g.ID].embedded = true
	}
	return r
})
