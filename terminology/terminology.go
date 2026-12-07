// Package terminology manages HL7 FHIR R4 ValueSets, ConceptMaps, and official
// Kenya DHA identifier system URIs across all six Digital Health Agency guides.
package terminology

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sort"
	"strings"
	"sync"

	"github.com/villefridus-ii-gitau/kenya-fhir/internal/suggest"
)

// ErrUnmappedClinicalCode is returned when a local code has no approved ConceptMap translation.
// Clinical terminology cannot be fabricated automatically.
var ErrUnmappedClinicalCode = errors.New("unmapped local clinical code requires an approved ConceptMap entry")

// Coding represents a FHIR R4 Coding element.
type Coding struct {
	System  string `json:"system" yaml:"system"`
	Code    string `json:"code" yaml:"code"`
	Display string `json:"display,omitempty" yaml:"display,omitempty"`
}

// ValueSet holds allowed codes for a FHIR ValueSet binding.
type ValueSet struct {
	URL   string
	Codes map[string]Coding
}

// ConceptMap translates locally defined codes into approved FHIR CodeSystem codings.
type ConceptMap struct {
	Name         string
	SourceSystem string
	TargetSystem string
	Forward      map[string]Coding
	Reverse      map[string]string
}

// KenyaIdentifierSystems lists official Kenya DHA identifier system URIs.
var KenyaIdentifierSystems = map[string]string{
	"shaNumber":       "https://fhir.dha.go.ke/fhir/identifier/shanumber",
	"nationalId":      "https://fhir.dha.go.ke/fhir/identifier/nationalid",
	"phoneNumber":     "https://fhir.dha.go.ke/fhir/identifier/phonenumber",
	"householdNumber": "https://fhir.dha.go.ke/fhir/identifier/householdnumber",
	"mflCode":         "https://fhir.dha.go.ke/fhir/identifier/mflcode",
	"kmpdc":           "https://fhir.dha.go.ke/fhir/identifier/kmpdc",
}

// Registry manages ValueSets and approved ConceptMaps across all six Kenya DHA guides.
type Registry struct {
	mu          sync.RWMutex
	valueSets   map[string]*ValueSet
	conceptMaps map[string]*ConceptMap
	expansions  *Expansions
	seeded      bool
}

// NewRegistry returns a Registry preloaded with Kenya DHA and FHIR R4 core ValueSets and ConceptMaps.
func NewRegistry() *Registry {
	r := &Registry{
		valueSets:   make(map[string]*ValueSet),
		conceptMaps: make(map[string]*ConceptMap),
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureSeededLocked()
	return r
}

// ensureSeededLocked seeds the published defaults on first use so the zero
// value behaves like NewRegistry. The caller must hold the write lock.
func (r *Registry) ensureSeededLocked() {
	if r.seeded {
		return
	}
	r.ensureMaps()
	r.seedDefaultsLocked()
	r.seeded = true
}

func (r *Registry) seedDefaultsLocked() {
	r.registerValueSet("https://fhir.dha.go.ke/terminology/ValueSet/administrative-gender-vs", []Coding{
		{System: "http://hl7.org/fhir/administrative-gender", Code: "male", Display: "Male"},
		{System: "http://hl7.org/fhir/administrative-gender", Code: "female", Display: "Female"},
		{System: "http://hl7.org/fhir/administrative-gender", Code: "other", Display: "Other"},
		{System: "http://hl7.org/fhir/administrative-gender", Code: "unknown", Display: "Unknown"},
	})
	r.registerValueSet("http://hl7.org/fhir/ValueSet/administrative-gender", []Coding{
		{System: "http://hl7.org/fhir/administrative-gender", Code: "male", Display: "Male"},
		{System: "http://hl7.org/fhir/administrative-gender", Code: "female", Display: "Female"},
		{System: "http://hl7.org/fhir/administrative-gender", Code: "other", Display: "Other"},
		{System: "http://hl7.org/fhir/administrative-gender", Code: "unknown", Display: "Unknown"},
	})
	r.registerValueSet("http://hl7.org/fhir/ValueSet/marital-status", []Coding{
		{System: "http://terminology.hl7.org/CodeSystem/v3-MaritalStatus", Code: "S", Display: "Never Married"},
		{System: "http://terminology.hl7.org/CodeSystem/v3-MaritalStatus", Code: "M", Display: "Married"},
		{System: "http://terminology.hl7.org/CodeSystem/v3-MaritalStatus", Code: "D", Display: "Divorced"},
		{System: "http://terminology.hl7.org/CodeSystem/v3-MaritalStatus", Code: "W", Display: "Widowed"},
		{System: "http://terminology.hl7.org/CodeSystem/v3-MaritalStatus", Code: "U", Display: "Unmarried"},
		{System: "http://terminology.hl7.org/CodeSystem/v3-NullFlavor", Code: "UNK", Display: "Unknown"},
	})
	r.registerValueSet("http://hl7.org/fhir/ValueSet/fm-status", []Coding{
		{System: "http://hl7.org/fhir/fm-status", Code: "active", Display: "Active"},
		{System: "http://hl7.org/fhir/fm-status", Code: "cancelled", Display: "Cancelled"},
		{System: "http://hl7.org/fhir/fm-status", Code: "draft", Display: "Draft"},
		{System: "http://hl7.org/fhir/fm-status", Code: "entered-in-error", Display: "Entered in Error"},
	})
	r.registerValueSet("http://hl7.org/fhir/ValueSet/claim-use", []Coding{
		{System: "http://hl7.org/fhir/claim-use", Code: "claim", Display: "Claim"},
		{System: "http://hl7.org/fhir/claim-use", Code: "preauthorization", Display: "Preauthorization"},
		{System: "http://hl7.org/fhir/claim-use", Code: "predetermination", Display: "Predetermination"},
	})
	r.registerValueSet("http://hl7.org/fhir/ValueSet/encounter-status", []Coding{
		{System: "http://hl7.org/fhir/encounter-status", Code: "planned"},
		{System: "http://hl7.org/fhir/encounter-status", Code: "arrived"},
		{System: "http://hl7.org/fhir/encounter-status", Code: "triaged"},
		{System: "http://hl7.org/fhir/encounter-status", Code: "in-progress"},
		{System: "http://hl7.org/fhir/encounter-status", Code: "onleave"},
		{System: "http://hl7.org/fhir/encounter-status", Code: "finished"},
		{System: "http://hl7.org/fhir/encounter-status", Code: "cancelled"},
		{System: "http://hl7.org/fhir/encounter-status", Code: "entered-in-error"},
		{System: "http://hl7.org/fhir/encounter-status", Code: "unknown"},
	})
	r.registerValueSet("http://hl7.org/fhir/ValueSet/observation-status", []Coding{
		{System: "http://hl7.org/fhir/observation-status", Code: "registered"},
		{System: "http://hl7.org/fhir/observation-status", Code: "preliminary"},
		{System: "http://hl7.org/fhir/observation-status", Code: "final"},
		{System: "http://hl7.org/fhir/observation-status", Code: "amended"},
		{System: "http://hl7.org/fhir/observation-status", Code: "corrected"},
		{System: "http://hl7.org/fhir/observation-status", Code: "cancelled"},
		{System: "http://hl7.org/fhir/observation-status", Code: "entered-in-error"},
		{System: "http://hl7.org/fhir/observation-status", Code: "unknown"},
	})
	r.registerValueSet("http://hl7.org/fhir/ValueSet/medicationrequest-status", []Coding{
		{System: "http://hl7.org/fhir/CodeSystem/medicationrequest-status", Code: "active"},
		{System: "http://hl7.org/fhir/CodeSystem/medicationrequest-status", Code: "on-hold"},
		{System: "http://hl7.org/fhir/CodeSystem/medicationrequest-status", Code: "cancelled"},
		{System: "http://hl7.org/fhir/CodeSystem/medicationrequest-status", Code: "completed"},
		{System: "http://hl7.org/fhir/CodeSystem/medicationrequest-status", Code: "entered-in-error"},
		{System: "http://hl7.org/fhir/CodeSystem/medicationrequest-status", Code: "stopped"},
		{System: "http://hl7.org/fhir/CodeSystem/medicationrequest-status", Code: "draft"},
		{System: "http://hl7.org/fhir/CodeSystem/medicationrequest-status", Code: "unknown"},
	})
	r.registerValueSet("http://hl7.org/fhir/ValueSet/medicationrequest-intent", []Coding{
		{System: "http://hl7.org/fhir/CodeSystem/medicationrequest-intent", Code: "proposal"},
		{System: "http://hl7.org/fhir/CodeSystem/medicationrequest-intent", Code: "plan"},
		{System: "http://hl7.org/fhir/CodeSystem/medicationrequest-intent", Code: "order"},
		{System: "http://hl7.org/fhir/CodeSystem/medicationrequest-intent", Code: "original-order"},
		{System: "http://hl7.org/fhir/CodeSystem/medicationrequest-intent", Code: "reflex-order"},
		{System: "http://hl7.org/fhir/CodeSystem/medicationrequest-intent", Code: "filler-order"},
		{System: "http://hl7.org/fhir/CodeSystem/medicationrequest-intent", Code: "instance-order"},
		{System: "http://hl7.org/fhir/CodeSystem/medicationrequest-intent", Code: "option"},
	})

	// Pre-register standard Kenya administrative gender ConceptMap (e.g. M/F -> male/female)
	r.registerConceptMap("kenya-gender", "local", "https://fhir.dha.go.ke/terminology/CodeSystem/administrative-gender-cs", map[string]Coding{
		"M":       {System: "http://hl7.org/fhir/administrative-gender", Code: "male", Display: "Male"},
		"F":       {System: "http://hl7.org/fhir/administrative-gender", Code: "female", Display: "Female"},
		"MALE":    {System: "http://hl7.org/fhir/administrative-gender", Code: "male", Display: "Male"},
		"FEMALE":  {System: "http://hl7.org/fhir/administrative-gender", Code: "female", Display: "Female"},
		"male":    {System: "http://hl7.org/fhir/administrative-gender", Code: "male", Display: "Male"},
		"female":  {System: "http://hl7.org/fhir/administrative-gender", Code: "female", Display: "Female"},
		"other":   {System: "http://hl7.org/fhir/administrative-gender", Code: "other", Display: "Other"},
		"unknown": {System: "http://hl7.org/fhir/administrative-gender", Code: "unknown", Display: "Unknown"},
	})

	// Standard common Kenya diagnosis & SHA claim type ConceptMaps
	claims := map[string]Coding{
		"inpatient":     {System: "http://terminology.hl7.org/CodeSystem/claim-type", Code: "institutional", Display: "Institutional"},
		"outpatient":    {System: "http://terminology.hl7.org/CodeSystem/claim-type", Code: "professional", Display: "Professional"},
		"institutional": {System: "http://terminology.hl7.org/CodeSystem/claim-type", Code: "institutional", Display: "Institutional"},
		"professional":  {System: "http://terminology.hl7.org/CodeSystem/claim-type", Code: "professional", Display: "Professional"},
		"pharmacy":      {System: "http://terminology.hl7.org/CodeSystem/claim-type", Code: "pharmacy", Display: "Pharmacy"},
		"vision":        {System: "http://terminology.hl7.org/CodeSystem/claim-type", Code: "vision", Display: "Vision"},
		"oral":          {System: "http://terminology.hl7.org/CodeSystem/claim-type", Code: "oral", Display: "Oral"},
	}
	r.registerConceptMap("sha-claim-type", "local", "http://terminology.hl7.org/CodeSystem/claim-type", claims)
	const eclaims = "https://fhir.dha.go.ke/terminology/CodeSystem/claim-type-cs"
	local := make(map[string]Coding, len(claims))
	for k, c := range claims {
		c.System = eclaims
		local[k] = c
	}
	r.registerConceptMap("eclaims-claim-type", "local", eclaims, local)
}

// Expansions is an immutable snapshot of application-supplied ValueSets for
// terminology the published packages cannot resolve locally.
type Expansions struct{ sets map[string]map[[2]string]bool }

// Expansions returns the current snapshot, or nil before the first explicit registration.
func (r *Registry) Expansions() *Expansions {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.expansions
}

// ValidateCodeInValueSet looks up membership by exact ValueSet canonical and coding system.
func (e *Expansions) ValidateCodeInValueSet(ctx context.Context, system, code, canonical string) (bool, bool, error) {
	if err := ctx.Err(); err != nil {
		return false, false, err
	}
	set, ok := e.sets[canonical]
	return set[[2]string{system, code}], ok, nil
}

// ValidateCode leaves system-wide membership to the native terminology engine.
func (*Expansions) ValidateCode(context.Context, string, string) (bool, error) {
	return false, errors.New("a ValueSet binding is required for the local expansion")
}

// ensureMaps makes the zero value of Registry usable without a nil-map panic.
// The caller must hold the write lock.
func (r *Registry) ensureMaps() {
	if r.valueSets == nil {
		r.valueSets = make(map[string]*ValueSet)
	}
	if r.conceptMaps == nil {
		r.conceptMaps = make(map[string]*ConceptMap)
	}
}

// RegisterValueSet supplies a local expansion in addition to the published package terminology.
func (r *Registry) RegisterValueSet(url string, codings []Coding) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureSeededLocked()
	r.registerValueSet(url, codings)
	sets := make(map[string]map[[2]string]bool)
	if r.expansions != nil {
		sets = maps.Clone(r.expansions.sets)
	}
	members := make(map[[2]string]bool, len(codings))
	for _, coding := range codings {
		members[[2]string{coding.System, coding.Code}] = true
		members[[2]string{"", coding.Code}] = true
	}
	sets[url] = members
	r.expansions = &Expansions{sets: sets}
}

func (r *Registry) registerValueSet(url string, codings []Coding) {
	m := make(map[string]Coding, len(codings))
	for _, c := range codings {
		m[c.Code] = c
	}
	r.valueSets[url] = &ValueSet{URL: url, Codes: m}
}

// ValidateCodeInValueSet checks whether a code is permitted by the given ValueSet URL.
// Returns (true, true) if ValueSet is known and code is valid, (false, true) if known and invalid,
// or (true, false) if ValueSet is not locally expanded.
func (r *Registry) ValidateCodeInValueSet(valueSetURL, code string) (valid bool, knownVS bool) {
	if r == nil {
		return true, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureSeededLocked()
	cleanURL := strings.Split(valueSetURL, "|")[0]
	vs, ok := r.valueSets[cleanURL]
	if !ok {
		return true, false
	}
	_, exists := vs.Codes[code]
	return exists, true
}

// RegisterConceptMap registers an approved local-to-FHIR terminology mapping.
//
// Reverse mappings are deterministic: when multiple local codes map to the same
// target FHIR code, an exact match (localCode == coding.Code) is preferred, and
// otherwise the lexicographically smallest local code is selected.
func (r *Registry) RegisterConceptMap(name, sourceSystem, targetSystem string, entries map[string]Coding) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureSeededLocked()
	r.registerConceptMap(name, sourceSystem, targetSystem, entries)
}

// registerConceptMap registers a ConceptMap. The caller must hold the write
// lock and have ensured the maps exist.
func (r *Registry) registerConceptMap(name, sourceSystem, targetSystem string, entries map[string]Coding) {
	fwd := make(map[string]Coding, len(entries))
	rev := make(map[string]string, len(entries))

	keys := make([]string, 0, len(entries))
	for localCode := range entries {
		keys = append(keys, localCode)
	}
	sort.Strings(keys)

	for _, localCode := range keys {
		coding := entries[localCode]
		fwd[localCode] = coding
		if existing, exists := rev[coding.Code]; !exists || (localCode == coding.Code && existing != coding.Code) {
			rev[coding.Code] = localCode
		}
	}
	r.conceptMaps[name] = &ConceptMap{
		Name:         name,
		SourceSystem: sourceSystem,
		TargetSystem: targetSystem,
		Forward:      fwd,
		Reverse:      rev,
	}
}

// Translate converts an application local code using an approved ConceptMap.
// Returns ErrUnmappedClinicalCode if the map or code is absent.
func (r *Registry) Translate(mapName, localCode string) (Coding, error) {
	if r == nil {
		return Coding{}, fmt.Errorf("%w: terminology registry is not initialized; use NewRegistry", ErrUnmappedClinicalCode)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureSeededLocked()
	cm, ok := r.conceptMaps[mapName]
	if !ok {
		return Coding{}, fmt.Errorf("%w: ConceptMap %q is not registered%s",
			ErrUnmappedClinicalCode, mapName, suggest.KeyHint(mapName, r.conceptMaps))
	}
	coding, ok := cm.Forward[localCode]
	if !ok {
		codes := make([]string, 0, len(cm.Forward))
		for code := range cm.Forward {
			codes = append(codes, code)
		}
		return Coding{}, fmt.Errorf("%w: local code %q not found in ConceptMap %q%s",
			ErrUnmappedClinicalCode, localCode, mapName, suggest.Hint(localCode, codes))
	}
	return coding, nil
}

// ReverseTranslateInSystem is ReverseTranslate restricted to ConceptMap
// entries whose coding system equals system (when system is non-empty): a
// coding from another code system that merely shares the code text must not
// be translated through this map.
func (r *Registry) ReverseTranslateInSystem(mapName, system, fhirCode string) (string, bool) {
	if r == nil {
		return "", false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureSeededLocked()
	cm, ok := r.conceptMaps[mapName]
	if !ok {
		return "", false
	}
	keys := make([]string, 0, len(cm.Forward))
	for localCode := range cm.Forward {
		keys = append(keys, localCode)
	}
	sort.Strings(keys)
	var fallback string
	for _, localCode := range keys {
		coding := cm.Forward[localCode]
		if coding.Code != fhirCode {
			continue
		}
		if system != "" && coding.System != system {
			continue
		}
		if localCode == fhirCode {
			return localCode, true
		}
		if fallback == "" {
			fallback = localCode
		}
	}
	if fallback != "" {
		return fallback, true
	}
	return "", false
}

// ReverseTranslate maps a FHIR code back to its local application code if present in the ConceptMap.
func (r *Registry) ReverseTranslate(mapName, fhirCode string) (string, bool) {
	if r == nil {
		return "", false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureSeededLocked()
	cm, ok := r.conceptMaps[mapName]
	if !ok {
		return "", false
	}
	local, ok := cm.Reverse[fhirCode]
	return local, ok
}
