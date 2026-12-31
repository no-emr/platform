package client

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// NewFact is a structured fact to store (docs/data-model/ENVELOPE.md)
type NewFact struct {
	// ID names the fact within the request (e.g. acn_med_001) so links can refer to it
	ID       string `json:"id,omitempty"`
	FactType string `json:"fact_type"`
	// RawName is the statement as given, in the source's own words
	RawName string `json:"raw_name"`
	// Assertion is present, absent, possible or unknown; required except for measurements
	Assertion string `json:"assertion,omitempty"`
	// Subject is patient (default) or family
	Subject string `json:"subject,omitempty"`
	// Status is the clinical status of a medication, condition or allergy
	Status     string                 `json:"status,omitempty"`
	Data       map[string]interface{} `json:"data,omitempty"`
	Tags       []string               `json:"tags"`
	Confidence float64                `json:"confidence"`
	Links      []NewLink              `json:"links,omitempty"`
}

// NewLink links a new fact to another one
type NewLink struct {
	// Target is the ID of a fact in the same request or a stored fact_id
	Target       string  `json:"target"`
	Relationship string  `json:"relationship"`
	Rationale    string  `json:"rationale,omitempty"`
	Confidence   float64 `json:"confidence,omitempty"`
}

// FactWrite is a set of facts stored together, or not at all
type FactWrite struct {
	Facts []NewFact
	// Label is an optional note stored with the write
	Label string
	// IdempotencyKey makes a repeated write return the first one's result
	IdempotencyKey string
}

// FactsRecorded is the result of RecordFacts
type FactsRecorded struct {
	SourceID string `json:"source_id"`
	// FactIDs are the stored fact IDs in request order
	FactIDs []string `json:"fact_ids"`
	// ByLocalID maps NewFact.ID to the stored fact ID
	ByLocalID   map[string]string `json:"by_local_id"`
	LinksStored int               `json:"links_stored"`
	// Replayed: the idempotency key matched an earlier write; nothing new was stored
	Replayed bool `json:"replayed"`
}

// RecordFacts validates and stores structured facts (scope ingest). Any unknown
// tag, invalid link or failed safety rule refuses the whole write with an
// *APIError whose Code is INVALID_FACTS and whose Details say why.
func (c *Client) RecordFacts(ctx context.Context, apiKey, patientID string, w FactWrite) (*FactsRecorded, error) {
	body, err := json.Marshal(struct {
		Facts []NewFact `json:"facts"`
		Label string    `json:"label,omitempty"`
	}{w.Facts, w.Label})
	if err != nil {
		return nil, err
	}
	headers := map[string]string{}
	if w.IdempotencyKey != "" {
		headers["Idempotency-Key"] = w.IdempotencyKey
	}
	var out FactsRecorded
	if err := c.do(ctx, apiKey, http.MethodPost, patientPath(patientID, "facts"), bytes.NewReader(body), "application/json", headers, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Fact is a stored fact with its envelope
type Fact struct {
	FactID   string    `json:"fact_id"`
	FactType string    `json:"fact_type"`
	TS       time.Time `json:"ts"`
	// TSSource is stated, document, or received when the source gave no date
	TSSource  string `json:"ts_source"`
	RawName   string `json:"raw_name"`
	Assertion string `json:"assertion"`
	// Subject is empty for the patient, "family" for family history
	Subject    string                 `json:"subject,omitempty"`
	Status     string                 `json:"status,omitempty"`
	Data       map[string]interface{} `json:"data,omitempty"`
	Quantity   *Quantity              `json:"quantity,omitempty"`
	Tags       []string               `json:"tags"`
	Confidence float64                `json:"confidence"`
	// NeedsReview marks a fact that failed a safety-critical rule; do not rely on it unreviewed
	NeedsReview   bool     `json:"needs_review,omitempty"`
	ReviewReasons []string `json:"review_reasons,omitempty"`
	SourceID      string   `json:"source_id"`
}

// Quantity is a measurement as written and, when recognized, normalized
type Quantity struct {
	Value          *float64 `json:"value,omitempty"`
	Unit           string   `json:"unit,omitempty"`
	Normalized     *float64 `json:"value_normalized,omitempty"`
	NormalizedUnit string   `json:"unit_normalized,omitempty"`
	Analyte        string   `json:"analyte,omitempty"`
}

// Link is "source <LinkType> target" between two facts
type Link struct {
	LinkID       string  `json:"link_id"`
	SourceFactID string  `json:"source_fact_id"`
	LinkType     string  `json:"link_type"`
	Inverse      string  `json:"inverse,omitempty"`
	TargetFactID string  `json:"target_fact_id"`
	Rationale    string  `json:"rationale,omitempty"`
	Confidence   float64 `json:"confidence"`
	Origin       string  `json:"origin"`
}

// FactQuery filters GetFacts; the zero value returns the newest 100 facts.
// Tag filters include descendant tags. Dates are YYYY-MM-DD.
type FactQuery struct {
	FactTypes     []string
	TagsAny       []string
	TagsAll       []string
	TagsExclude   []string
	StartDate     string
	EndDate       string
	MinConfidence float64
	// IncludeNegated adds facts with assertion absent ("no chest pain"); Assertions overrides it
	IncludeNegated    bool
	Assertions        []string
	IncludeSuperseded bool
	ExcludeHistorical bool
	NeedsReviewOnly   bool
	IncludeLinks      bool
	// OrderBy is "ts DESC" (default), "ts ASC", "confidence DESC" or "fact_type ASC"
	OrderBy string
	Limit   int // 1-500, default 100
	Offset  int
}

// FactPage is the result of GetFacts
type FactPage struct {
	Facts      []Fact `json:"facts"`
	Links      []Link `json:"links,omitempty"`
	TotalCount int    `json:"total_count"`
	HasMore    bool   `json:"has_more"`
}

// GetFacts queries a patient's facts (scope read)
func (c *Client) GetFacts(ctx context.Context, apiKey, patientID string, q FactQuery) (*FactPage, error) {
	v := params{}
	v.list("fact_types", q.FactTypes)
	v.list("tags_any", q.TagsAny)
	v.list("tags_all", q.TagsAll)
	v.list("tags_exclude", q.TagsExclude)
	v.list("assertions", q.Assertions)
	v.text("start_date", q.StartDate)
	v.text("end_date", q.EndDate)
	v.text("order_by", q.OrderBy)
	if q.MinConfidence != 0 {
		v.text("min_confidence", strconv.FormatFloat(q.MinConfidence, 'g', -1, 64))
	}
	v.flag("include_negated", q.IncludeNegated)
	v.flag("include_superseded", q.IncludeSuperseded)
	v.flag("needs_review", q.NeedsReviewOnly)
	v.flag("include_links", q.IncludeLinks)
	if q.ExcludeHistorical {
		v.text("include_historical", "false")
	}
	v.number("limit", q.Limit)
	v.number("offset", q.Offset)
	return get[FactPage](ctx, c, apiKey, patientPath(patientID, "facts"), v)
}

// RelatedQuery bounds RelatedFacts
type RelatedQuery struct {
	LinkTypes []string
	// Direction is both (default), outgoing or incoming
	Direction string
	Depth     int // 1-3, default 1
}

// FactGraph is the part of the fact graph around one fact
type FactGraph struct {
	RootFactID string `json:"root_fact_id"`
	Facts      []Fact `json:"facts"`
	Links      []Link `json:"links"`
	Truncated  bool   `json:"truncated"`
}

// RelatedFacts walks the links from one fact (scope read)
func (c *Client) RelatedFacts(ctx context.Context, apiKey, patientID, factID string, q RelatedQuery) (*FactGraph, error) {
	v := params{}
	v.list("link_types", q.LinkTypes)
	v.text("direction", q.Direction)
	v.number("depth", q.Depth)
	return get[FactGraph](ctx, c, apiKey, patientPath(patientID, "facts/"+url.PathEscape(factID)+"/related"), v)
}

// TimelineQuery filters Timeline
type TimelineQuery struct {
	OrganSystems []string
	FactTypes    []string
	StartDate    string
	EndDate      string
	// GroupBy is day (default), week, month or year
	GroupBy string
}

// Timeline is a patient's facts in chronological order
type Timeline struct {
	Buckets    []TimelineBucket `json:"timeline"`
	TotalCount int              `json:"total_count"`
	// Truncated: more than 500 events matched; narrow the range
	Truncated bool `json:"truncated"`
}

// TimelineBucket is one period of a timeline
type TimelineBucket struct {
	Date   string          `json:"date"`
	Events []TimelineEvent `json:"events"`
}

// TimelineEvent is one fact on a timeline
type TimelineEvent struct {
	FactID      string    `json:"fact_id"`
	FactType    string    `json:"fact_type"`
	TS          time.Time `json:"ts"`
	TSSource    string    `json:"ts_source"`
	RawName     string    `json:"raw_name"`
	Assertion   string    `json:"assertion"`
	Status      string    `json:"status,omitempty"`
	Tags        []string  `json:"tags"`
	NeedsReview bool      `json:"needs_review,omitempty"`
}

// Timeline returns a patient's timeline (scope read)
func (c *Client) Timeline(ctx context.Context, apiKey, patientID string, q TimelineQuery) (*Timeline, error) {
	v := params{}
	v.list("organ_systems", q.OrganSystems)
	v.list("fact_types", q.FactTypes)
	v.text("start_date", q.StartDate)
	v.text("end_date", q.EndDate)
	v.text("group_by", q.GroupBy)
	return get[Timeline](ctx, c, apiKey, patientPath(patientID, "timeline"), v)
}

// PatientSummary is the current state of a record
type PatientSummary struct {
	PatientID   string    `json:"patient_id"`
	GeneratedAt time.Time `json:"summary_generated_at"`
	// Sections by name: conditions, possible_conditions, medications, allergies, recent_labs, ...
	Sections map[string][]Fact `json:"sections"`
	// AllergyStatus is recorded, none_known or not_recorded. not_recorded means
	// nobody has asked; it is not evidence of no allergies.
	AllergyStatus string `json:"allergy_status"`
	// NeedsReview lists current facts that failed a safety-critical rule
	NeedsReview []Fact `json:"needs_review"`
}

// PatientSummary returns a patient's current state (scope read). Without
// sections it returns the default ones.
func (c *Client) PatientSummary(ctx context.Context, apiKey, patientID string, sections ...string) (*PatientSummary, error) {
	v := params{}
	v.list("sections", sections)
	return get[PatientSummary](ctx, c, apiKey, patientPath(patientID, "summary"), v)
}

func patientPath(patientID, rest string) string {
	return "/v1/patients/" + url.PathEscape(patientID) + "/" + rest
}

func get[T any](ctx context.Context, c *Client, apiKey, path string, v params) (*T, error) {
	if len(v) > 0 {
		path += "?" + url.Values(v).Encode()
	}
	var out T
	if err := c.do(ctx, apiKey, http.MethodGet, path, nil, "", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// params collects query parameters, leaving out empty ones
type params url.Values

func (p params) text(name, v string) {
	if v != "" {
		p[name] = []string{v}
	}
}

func (p params) list(name string, v []string) { p.text(name, strings.Join(v, ",")) }

func (p params) number(name string, v int) {
	if v != 0 {
		p.text(name, strconv.Itoa(v))
	}
}

func (p params) flag(name string, v bool) {
	if v {
		p.text(name, "true")
	}
}
