// Package share builds the visit summary and the share links that carry a
// fixed copy of it (design.md §3.5). The summary is assembled by code from
// facts as stored; nothing in it is written by a model, and it makes no
// clinical judgment: it reports what sources said, and where they disagree.
package share

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/no-emr/platform/internal/clinical"
)

// Section states (design.md §3.5)
const (
	StateRecorded    = "recorded"     // at least one current fact, with its source
	StateNoneKnown   = "none_known"   // someone stated there are none
	StateNotRecorded = "not_recorded" // nobody has said; not evidence of absence
	StateNeedsReview = "needs_review" // a fact failed a safety check and is unconfirmed
)

// Template lists a summary's sections. Templates are data: a specialty can
// add one without new code.
type Template struct {
	Name     string
	Sections []SectionSpec
}

// SectionSpec says which facts fill a section
type SectionSpec struct {
	Key      string
	Title    string
	FactType string
	// Current keeps only facts that are present and active or of unknown
	// status (and, for medications, not past their stated end date)
	Current bool
	// Within keeps facts dated in this window before the summary (0: any time)
	Within time.Duration
	// Max items shown; the rest are counted
	Max int
}

// DefaultTemplate is the general visit summary
var DefaultTemplate = Template{Name: "general", Sections: []SectionSpec{
	{Key: "allergies", Title: "Allergies", FactType: "FACT_ALLERGY", Current: true, Max: 20},
	{Key: "medications", Title: "Medications", FactType: "FACT_MEDICATION", Current: true, Max: 25},
	{Key: "conditions", Title: "Conditions", FactType: "FACT_CONDITION", Current: true, Max: 20},
	{Key: "results", Title: "Recent results", FactType: "FACT_LAB", Within: 365 * 24 * time.Hour, Max: 15},
}}

// Summary is the visit summary
type Summary struct {
	PatientID   string    `json:"patient_id"`
	Template    string    `json:"template"`
	GeneratedAt time.Time `json:"generated_at"`
	Sections    []Section `json:"sections"`
	// LeftOut counts items the owner took out of a shared copy; they are not named
	LeftOut int `json:"left_out,omitempty"`
}

// Section is one part of the summary
type Section struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	State string `json:"state"`
	Items []Item `json:"items"`
	// Absent are facts stating something is not the case ("no known drug allergies")
	Absent []Item `json:"absent,omitempty"`
	// More counts items beyond the section's limit
	More int `json:"more,omitempty"`
}

// Item is one fact as shown, with its source
type Item struct {
	FactID      string            `json:"fact_id"`
	SourceID    string            `json:"source_id"`
	RawName     string            `json:"raw_name"`
	Date        string            `json:"date,omitempty"`
	Status      string            `json:"status,omitempty"`
	Value       *float64          `json:"value,omitempty"`
	Unit        string            `json:"unit,omitempty"`
	NeedsReview bool              `json:"needs_review,omitempty"`
	Details     map[string]string `json:"details,omitempty"`
	// AlsoRecorded are other current facts about the same item from other
	// sources, shown side by side when they are worded differently
	AlsoRecorded []Item `json:"also_recorded,omitempty"`
}

// FactReader reads a record's facts (implemented by clinical.PostgresFactStore)
type FactReader interface {
	QueryFacts(ctx context.Context, q clinical.FactQuery) ([]clinical.StoredFact, int, error)
}

// detailFields are data fields copied into items as written, by fact type
var detailFields = map[string][]string{
	"FACT_MEDICATION": {"dose_value", "dose_unit", "frequency", "route", "duration"},
	"FACT_ALLERGY":    {"reaction", "severity"},
}

// Build assembles the summary for one record from its current facts. Facts
// in exclude are left out and counted, not named.
func Build(ctx context.Context, facts FactReader, tenantID, patientID string, t Template, now time.Time, exclude map[string]bool) (*Summary, error) {
	s := &Summary{PatientID: patientID, Template: t.Name, GeneratedAt: now.UTC().Truncate(time.Second)}
	for _, spec := range t.Sections {
		q := clinical.FactQuery{TenantID: tenantID, PatientID: patientID, FactTypes: []string{spec.FactType},
			IncludeNegated: true, Limit: 500}
		if spec.Within > 0 {
			start := now.Add(-spec.Within)
			q.Start = &start
		}
		rows, _, err := facts.QueryFacts(ctx, q)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", spec.Key, err)
		}
		sec, left := buildSection(spec, rows, now, exclude)
		s.Sections = append(s.Sections, sec)
		s.LeftOut += left
	}
	return s, nil
}

func buildSection(spec SectionSpec, rows []clinical.StoredFact, now time.Time, exclude map[string]bool) (Section, int) {
	sec := Section{Key: spec.Key, Title: spec.Title, Items: []Item{}}
	left := 0
	type group struct {
		key   string
		facts []clinical.StoredFact
	}
	var order []string
	groups := map[string]*group{}
	for _, f := range rows {
		if f.Subject != "" && f.Subject != "patient" {
			continue
		}
		if exclude[f.FactID] {
			left++
			continue
		}
		if f.Assertion == "absent" {
			sec.Absent = append(sec.Absent, item(f))
			continue
		}
		if spec.Current && !current(f, now) {
			continue
		}
		key := groupKey(f)
		g, ok := groups[key]
		if !ok {
			g = &group{key: key}
			groups[key] = g
			order = append(order, key)
		}
		g.facts = append(g.facts, f)
	}
	var items []Item
	for _, key := range order {
		g := groups[key]
		sort.SliceStable(g.facts, func(i, j int) bool { return g.facts[i].TS.After(g.facts[j].TS) })
		it := item(g.facts[0])
		seen := map[string]bool{normalized(g.facts[0].RawName): true}
		for _, other := range g.facts[1:] {
			if other.SourceID == g.facts[0].SourceID || seen[normalized(other.RawName)] {
				continue
			}
			seen[normalized(other.RawName)] = true
			it.AlsoRecorded = append(it.AlsoRecorded, item(other))
		}
		items = append(items, it)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Date > items[j].Date })
	review := false
	for _, it := range items {
		review = review || it.NeedsReview
	}
	if spec.Max > 0 && len(items) > spec.Max {
		sec.More = len(items) - spec.Max
		items = items[:spec.Max]
	}
	sec.Items = append(sec.Items, items...)
	switch {
	case review:
		sec.State = StateNeedsReview
	case len(sec.Items) > 0:
		sec.State = StateRecorded
	case len(sec.Absent) > 0:
		sec.State = StateNoneKnown
	default:
		sec.State = StateNotRecorded
	}
	return sec, left
}

// current: present, active or unknown, and not past a stated end date
func current(f clinical.StoredFact, now time.Time) bool {
	if f.Assertion != "present" || (f.Status != "" && f.Status != "active" && f.Status != "unknown") {
		return false
	}
	if end := clinical.EndDate(f.FactType, f.Data); end != nil && end.Before(now.Truncate(24*time.Hour)) {
		return false
	}
	return true
}

// groupKey is what makes two facts the same item: the name the current-state
// views group by, or for results the analyte or wording
func groupKey(f clinical.StoredFact) string {
	if name := clinical.GroupName(f.FactType, f.RawName, f.Data); name != "" {
		return name
	}
	if f.Quantity != nil && f.Quantity.Analyte != "" {
		return "analyte:" + f.Quantity.Analyte
	}
	if name, ok := f.Data["test_name"].(string); ok && name != "" {
		return normalized(name)
	}
	return normalized(f.RawName)
}

func normalized(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

func item(f clinical.StoredFact) Item {
	// A flagged fact a person has confirmed no longer needs review
	it := Item{FactID: f.FactID, SourceID: f.SourceID, RawName: f.RawName, Status: f.Status,
		NeedsReview: f.NeedsReview && f.Review != "confirmed"}
	if !f.TS.IsZero() {
		it.Date = f.TS.UTC().Format("2006-01-02")
	}
	if f.Quantity != nil && f.Quantity.Value != nil {
		it.Value, it.Unit = f.Quantity.Value, f.Quantity.Unit
	}
	for _, k := range detailFields[f.FactType] {
		if v, ok := f.Data[k]; ok && v != nil && fmt.Sprint(v) != "" {
			if it.Details == nil {
				it.Details = map[string]string{}
			}
			it.Details[k] = fmt.Sprint(v)
		}
	}
	return it
}

// Sources lists the documents the summary cites, in order of first mention
func (s *Summary) Sources() []string {
	var out []string
	seen := map[string]bool{}
	add := func(it Item) {
		if !seen[it.SourceID] {
			seen[it.SourceID] = true
			out = append(out, it.SourceID)
		}
	}
	for _, sec := range s.Sections {
		for _, it := range sec.Items {
			add(it)
			for _, o := range it.AlsoRecorded {
				add(o)
			}
		}
		for _, it := range sec.Absent {
			add(it)
		}
	}
	return out
}
