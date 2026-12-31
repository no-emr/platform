// Package clinical turns model extractions into validated, persisted clinical
// facts: extraction parsing, ontology validation, the fact store, patient
// identity, and patient-facing summaries.
package clinical

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

// Tag is one canonical ontology tag
type Tag struct {
	ID               string            `json:"tag_id"`
	Axis             string            `json:"axis"`
	Category         string            `json:"category,omitempty"`
	DisplayName      string            `json:"display_name"`
	Definition       string            `json:"definition,omitempty"`
	ParentTags       []string          `json:"parent_tags,omitempty"`
	Synonyms         []string          `json:"synonyms,omitempty"`
	Examples         []string          `json:"examples,omitempty"`
	AssociatedOrgans []string          `json:"associated_organs,omitempty"`
	Attributes       map[string]string `json:"attributes,omitempty"`
	Deprecated       bool              `json:"deprecated,omitempty"`
}

// LinkType is a typed, directed edge between two facts ("source <type> target")
type LinkType struct {
	Type        string   `json:"link_type"`
	Inverse     string   `json:"inverse"`
	Description string   `json:"description"`
	From        []string `json:"from"` // allowed source fact types; "*" = any
	To          []string `json:"to"`   // allowed target fact types; "*" = any
}

// Allows reports whether the link type may connect a fact of type from to a fact of type to
func (l LinkType) Allows(from, to string) bool {
	return matchesAny(l.From, from) && matchesAny(l.To, to)
}

func matchesAny(allowed []string, factType string) bool {
	for _, a := range allowed {
		if a == "*" || a == factType {
			return true
		}
	}
	return false
}

// CodeMapping maps a tag to a code in a free external code system
type CodeMapping struct {
	Tag     string `json:"tag_id"`
	System  string `json:"code_system"` // atc | icd11 | loinc
	Code    string `json:"code"`
	Display string `json:"display,omitempty"`
	// Match is exact (same meaning) or broader (the code covers more than the tag)
	Match string `json:"match"`
	// Verified is set once checked against the publisher's browser
	Verified bool `json:"verified"`
}

// CodeSystems are the external code systems tags map to (all free to use)
var CodeSystems = map[string]bool{"atc": true, "icd11": true, "loinc": true}

// Ontology is the loaded canonical tag set
type Ontology struct {
	Version      string        `json:"version"`
	SourceSHA256 string        `json:"source_sha256"`
	Tags         []Tag         `json:"tags"`
	LinkTypes    []LinkType    `json:"link_types"`
	CodeMappings []CodeMapping `json:"code_mappings,omitempty"`

	index    map[string]*Tag
	children map[string][]string
	links    map[string]LinkType
	codes    map[string][]CodeMapping
}

// LoadOntology reads the generated ontology JSON
func LoadOntology(path string) (*Ontology, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read ontology %s: %w", path, err)
	}
	var o Ontology
	if err := json.Unmarshal(data, &o); err != nil {
		return nil, fmt.Errorf("parse ontology %s: %w", path, err)
	}
	if err := o.build(); err != nil {
		return nil, err
	}
	return &o, nil
}

// build indexes tags and checks referential integrity
func (o *Ontology) build() error {
	o.index = make(map[string]*Tag, len(o.Tags))
	o.children = make(map[string][]string)
	for i := range o.Tags {
		t := &o.Tags[i]
		if _, dup := o.index[t.ID]; dup {
			return fmt.Errorf("ontology: duplicate tag %s", t.ID)
		}
		o.index[t.ID] = t
	}

	var problems []string
	for _, t := range o.Tags {
		for _, p := range t.ParentTags {
			if _, ok := o.index[p]; !ok {
				problems = append(problems, fmt.Sprintf("%s: unknown parent tag %s", t.ID, p))
				continue
			}
			o.children[p] = append(o.children[p], t.ID)
		}
		for _, organ := range t.AssociatedOrgans {
			if _, ok := o.index[organ]; !ok {
				problems = append(problems, fmt.Sprintf("%s: unknown associated organ %s", t.ID, organ))
			}
		}
	}
	o.links = make(map[string]LinkType, len(o.LinkTypes))
	for _, l := range o.LinkTypes {
		if _, dup := o.links[l.Type]; dup {
			problems = append(problems, fmt.Sprintf("duplicate link type %s", l.Type))
		}
		o.links[l.Type] = l
		for _, ft := range append(append([]string{}, l.From...), l.To...) {
			if ft != "*" && !(strings.HasPrefix(ft, "FACT_") && o.index[ft] != nil) {
				problems = append(problems, fmt.Sprintf("link type %s: unknown fact type %s", l.Type, ft))
			}
		}
	}
	o.codes = make(map[string][]CodeMapping)
	seenCodes := map[string]bool{}
	for _, m := range o.CodeMappings {
		key := m.Tag + "|" + m.System + "|" + m.Code
		switch {
		case o.index[m.Tag] == nil:
			problems = append(problems, fmt.Sprintf("code mapping: unknown tag %s", m.Tag))
		case !CodeSystems[m.System]:
			problems = append(problems, fmt.Sprintf("code mapping %s: unknown code system %s", m.Tag, m.System))
		case m.Match != "exact" && m.Match != "broader":
			problems = append(problems, fmt.Sprintf("code mapping %s: match must be exact or broader", m.Tag))
		case seenCodes[key]:
			problems = append(problems, fmt.Sprintf("code mapping %s: duplicate %s %s", m.Tag, m.System, m.Code))
		}
		seenCodes[key] = true
		o.codes[m.Tag] = append(o.codes[m.Tag], m)
	}
	for _, kids := range o.children {
		sort.Strings(kids)
	}
	if len(problems) > 0 {
		sort.Strings(problems)
		return fmt.Errorf("ontology: %d integrity errors:\n  %s", len(problems), strings.Join(problems, "\n  "))
	}
	return nil
}

// LinkType returns the link type by name
func (o *Ontology) LinkType(name string) (LinkType, bool) {
	l, ok := o.links[name]
	return l, ok
}

// Codes returns the external code mappings of a tag
func (o *Ontology) Codes(tag string) []CodeMapping {
	return o.codes[tag]
}

// Tag returns the tag by ID
func (o *Ontology) Tag(id string) (Tag, bool) {
	t, ok := o.index[id]
	if !ok {
		return Tag{}, false
	}
	return *t, true
}

// Has reports whether id is a known, non-deprecated tag
func (o *Ontology) Has(id string) bool {
	t, ok := o.index[id]
	return ok && !t.Deprecated
}

// IsFactType reports whether id is a known FACT_* tag
func (o *Ontology) IsFactType(id string) bool {
	return strings.HasPrefix(id, "FACT_") && o.Has(id)
}

// Validate splits a fact's tags into known and unknown tags, de-duplicated and
// in input order. It does not mutate the fact.
func (o *Ontology) Validate(f *Fact) (valid []string, rejected []string) {
	seen := make(map[string]bool, len(f.Tags))
	for _, raw := range f.Tags {
		tag := strings.TrimSpace(raw)
		if tag == "" || seen[tag] {
			continue
		}
		seen[tag] = true
		if o.Has(tag) {
			valid = append(valid, tag)
		} else {
			rejected = append(rejected, tag)
		}
	}
	return valid, rejected
}

// Descendants returns tag and every tag below it in the parent_tags hierarchy
func (o *Ontology) Descendants(tag string) []string {
	if _, ok := o.index[tag]; !ok {
		return nil
	}
	out := []string{tag}
	seen := map[string]bool{tag: true}
	for i := 0; i < len(out); i++ {
		for _, child := range o.children[out[i]] {
			if !seen[child] {
				seen[child] = true
				out = append(out, child)
			}
		}
	}
	return out
}

// TagsByAxis returns tags on the given axes (e.g. "MEDCLASS"), sorted by ID
func (o *Ontology) TagsByAxis(axes ...string) []Tag {
	want := make(map[string]bool, len(axes))
	for _, a := range axes {
		want[a] = true
	}
	var out []Tag
	for _, t := range o.Tags {
		if want[t.Axis] && !t.Deprecated {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Suggest returns up to n known tags that best match an unknown tag
func (o *Ontology) Suggest(unknown string, n int) []string {
	unknown = strings.ToUpper(strings.TrimSpace(unknown))
	type scored struct {
		id    string
		score int
	}
	var candidates []scored
	words := strings.Split(unknown, "_")
	for _, t := range o.Tags {
		if t.Deprecated {
			continue
		}
		score := 0
		if strings.Contains(t.ID, unknown) || strings.Contains(unknown, t.ID) {
			score += 10
		}
		for _, w := range words {
			if len(w) > 2 && strings.Contains(t.ID, w) {
				score += 2
			}
		}
		if score > 0 {
			candidates = append(candidates, scored{t.ID, score})
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		return candidates[i].id < candidates[j].id
	})
	out := make([]string, 0, n)
	for i := 0; i < len(candidates) && i < n; i++ {
		out = append(out, candidates[i].id)
	}
	return out
}

// MarshalJSON output is deterministic: tags and relations keep generation order
func (o *Ontology) encode() ([]byte, error) {
	data, err := json.MarshalIndent(o, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}
