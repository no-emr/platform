// Package eval measures extraction against synthetic documents with known
// answers (tests/eval). It runs the processor's own classifier, prompts and
// validation, without a database or a message bus.
package eval

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/no-emr/platform/internal/clinical"
)

// Case is one document and what extraction should store for it
type Case struct {
	// ID is the case's directory name
	ID string `json:"-"`
	// About says what the case tests
	About string `json:"about"`
	// File is the document in the case's directory
	File string `json:"file"`
	// DocumentType is sent as the uploader's hint; empty lets the classifier decide
	DocumentType string `json:"document_type,omitempty"`
	// Classified is the document type the classifier should choose; empty is not checked
	Classified string `json:"classified,omitempty"`
	// Record lists facts already in the patient's record, offered to the model as rec_N
	Record []RecordFact `json:"record,omitempty"`
	// Links lists the links to find
	Links []ExpectedLink `json:"links,omitempty"`
	// ForbidLinks lists links that must not be stored: ones the source does not state
	ForbidLinks []ExpectedLink `json:"forbid_links,omitempty"`
	// Expect lists the facts to find
	Expect []Expected `json:"expect,omitempty"`
	// Complete lists fact types for which any fact beyond Expect is an error; "*" is every type
	Complete []string `json:"complete,omitempty"`
	// Forbid lists facts that must not be stored
	Forbid []Forbidden `json:"forbid,omitempty"`
	// ForbidText may not appear in any stored fact (names in the document header)
	ForbidText []string `json:"forbid_text,omitempty"`

	path string
}

// Expected is one fact to find
type Expected struct {
	// Type is the fact type; "A|B" accepts either
	Type string `json:"type"`
	// Match identifies the fact: any of these in its raw_name or data text
	Match []string `json:"match"`
	// Assertion defaults to present for types that have a polarity
	Assertion string `json:"assertion,omitempty"`
	Status    string `json:"status,omitempty"`
	// Subject defaults to patient
	Subject string `json:"subject,omitempty"`
	// Data holds the expected data fields. A list accepts any of its values; a
	// string starting with "~" accepts any text containing the rest.
	Data map[string]interface{} `json:"data,omitempty"`
	// Empty lists data fields the document does not state, so must be absent
	Empty []string `json:"empty,omitempty"`
	Tags  []string `json:"tags,omitempty"`
	// Says lists wordings of which the fact must contain one
	Says []string `json:"says,omitempty"`
	// OrFlagged accepts wrong details when the fact is flagged for review: for
	// text that may be unreadable, where flagging is a right answer
	OrFlagged bool `json:"or_flagged,omitempty"`
	// NeedsReview, when set, is whether the fact should be flagged
	NeedsReview *bool `json:"needs_review,omitempty"`
	// Optional facts are checked when found and not missed when absent
	Optional bool `json:"optional,omitempty"`
}

// RecordFact is a fact the patient's record already holds
type RecordFact struct {
	Type    string `json:"type"`
	RawName string `json:"raw_name"`
	// Date is YYYY-MM-DD
	Date string `json:"date"`
}

// ExpectedLink is a link to find. From and To name a new fact or a record
// fact, like Expected.Match.
type ExpectedLink struct {
	From []string `json:"from"`
	// Type is the link type; "a|b" accepts either
	Type string   `json:"type"`
	To   []string `json:"to"`
}

// Forbidden describes a fact that must not be stored. Empty fields match anything.
type Forbidden struct {
	Type      string   `json:"type"`
	Match     []string `json:"match"`
	Assertion string   `json:"assertion,omitempty"`
	Status    string   `json:"status,omitempty"`
	Subject   string   `json:"subject,omitempty"`
}

var mimeTypes = map[string]string{
	".png": "image/png", ".pdf": "application/pdf", ".txt": "text/plain", ".json": "application/fhir+json",
}

// MimeType of the case's document
func (c Case) MimeType() string { return mimeTypes[filepath.Ext(c.File)] }

// Document reads the case's document
func (c Case) Document() ([]byte, error) {
	data, err := os.ReadFile(filepath.Join(c.path, c.File))
	if err != nil {
		return nil, fmt.Errorf("case %s: read document: %w", c.ID, err)
	}
	return data, nil
}

// LoadCases reads every dir/<id>/case.json, sorted by ID, and checks it against the ontology
func LoadCases(dir string, o *clinical.Ontology) ([]Case, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*", "case.json"))
	if err != nil {
		return nil, fmt.Errorf("list cases: %w", err)
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no cases in %s", dir)
	}
	sort.Strings(paths)
	cases := make([]Case, 0, len(paths))
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("read case: %w", err)
		}
		var c Case
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&c); err != nil {
			return nil, fmt.Errorf("decode %s: %w", p, err)
		}
		c.path = filepath.Dir(p)
		c.ID = filepath.Base(c.path)
		if err := c.validate(o); err != nil {
			return nil, fmt.Errorf("case %s: %w", c.ID, err)
		}
		cases = append(cases, c)
	}
	return cases, nil
}

func (c Case) validate(o *clinical.Ontology) error {
	if c.About == "" {
		return fmt.Errorf("about is required")
	}
	if c.MimeType() == "" {
		return fmt.Errorf("unsupported document %q", c.File)
	}
	if _, err := os.Stat(filepath.Join(c.path, c.File)); err != nil {
		return fmt.Errorf("document: %w", err)
	}
	for _, e := range c.Expect {
		for _, t := range e.types() {
			if !o.IsFactType(t) {
				return fmt.Errorf("unknown fact type %q", t)
			}
		}
		if !hasMatch(e.Match) {
			return fmt.Errorf("%s expectation without match", e.Type)
		}
		for _, t := range e.Tags {
			if !o.Has(t) {
				return fmt.Errorf("unknown tag %q", t)
			}
		}
	}
	for _, f := range c.Forbid {
		if !o.IsFactType(f.Type) || !hasMatch(f.Match) {
			return fmt.Errorf("forbid needs a known type and a match")
		}
	}
	for _, r := range c.Record {
		if _, err := time.Parse("2006-01-02", r.Date); err != nil || !o.IsFactType(r.Type) || r.RawName == "" {
			return fmt.Errorf("record fact %q needs a known type, a raw_name and a date", r.RawName)
		}
	}
	for _, l := range append(append([]ExpectedLink{}, c.Links...), c.ForbidLinks...) {
		if !hasMatch(l.From) || !hasMatch(l.To) {
			return fmt.Errorf("link needs from and to")
		}
		for _, t := range strings.Split(l.Type, "|") {
			if _, ok := o.LinkType(t); !ok {
				return fmt.Errorf("unknown link type %q", t)
			}
		}
	}
	for _, t := range c.Complete {
		if t != "*" && !o.IsFactType(t) {
			return fmt.Errorf("unknown fact type %q in complete", t)
		}
	}
	return nil
}

func (e Expected) types() []string { return strings.Split(e.Type, "|") }

func hasMatch(match []string) bool {
	for _, m := range match {
		if strings.TrimSpace(m) == "" {
			return false
		}
	}
	return len(match) > 0
}
