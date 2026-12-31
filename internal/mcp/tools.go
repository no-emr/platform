// Package mcp implements the NoEMR MCP tools over internal/clinical. Read tools
// and write tools (write_tools.go) are tenant-scoped; the tenant comes from the
// authenticated session, never from tool arguments.
package mcp

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/tenant"
	"github.com/no-emr/platform/pkg/logger"
)

// Error codes returned in {"error": {"code": ...}}
const (
	CodePatientNotFound  = "PATIENT_NOT_FOUND"
	CodeInvalidTag       = "INVALID_TAG"
	CodeInvalidDateRange = "INVALID_DATE_RANGE"
	CodeInvalidArgument  = "INVALID_ARGUMENT"
	CodeDatabaseError    = "DATABASE_ERROR"
	CodeUnauthenticated  = "UNAUTHENTICATED"
	CodeRateLimited      = "RATE_LIMITED"
)

// ToolError is a structured tool failure
type ToolError struct {
	Code    string                 `json:"code"`
	Message string                 `json:"message"`
	Details map[string]interface{} `json:"details,omitempty"`
}

func (e *ToolError) Error() string { return e.Code + ": " + e.Message }

// PatientChecker confirms a patient exists for a tenant
type PatientChecker interface {
	Exists(ctx context.Context, tenantID, patientID string) (bool, error)
}

// Tools holds the dependencies of the MCP tool handlers
type Tools struct {
	writer   Writer
	limiter  RateLimiter
	facts    clinical.FactStore
	patients PatientChecker
	ontology *clinical.Ontology
	now      func() time.Time
}

// NewTools creates the tool set
func NewTools(facts clinical.FactStore, patients PatientChecker, ontology *clinical.Ontology) *Tools {
	return &Tools{facts: facts, patients: patients, ontology: ontology, now: time.Now}
}

// RateLimiter counts a tenant's tool call, returning *tenant.LimitError over
// the limit (implemented by tenant.Limiter)
type RateLimiter interface {
	Allow(ctx context.Context, tenantID string) error
}

// WithLimiter counts every tool call against the tenant's rate limits
func (t *Tools) WithLimiter(l RateLimiter) *Tools {
	t.limiter = l
	return t
}

// allow counts one tool call
func (t *Tools) allow(ctx context.Context, tenantID string) *ToolError {
	if t.limiter == nil {
		return nil
	}
	err := t.limiter.Allow(ctx, tenantID)
	var limit *tenant.LimitError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &limit):
		return &ToolError{Code: CodeRateLimited, Message: limit.Error(),
			Details: map[string]interface{}{"period": limit.Period, "retry_after_seconds": limit.Seconds()}}
	case errors.Is(err, tenant.ErrNotFound):
		return unauthenticated()
	}
	return dbError(err)
}

// FactView is the compact fact representation returned by tools
type FactView struct {
	FactID    string `json:"fact_id"`
	FactType  string `json:"fact_type"`
	TS        string `json:"ts"`
	TSSource  string `json:"ts_source"`
	RawName   string `json:"raw_name"`
	Assertion string `json:"assertion"`
	// Subject is omitted for the patient; "family" for family history
	Subject       string                 `json:"subject,omitempty"`
	Status        string                 `json:"status,omitempty"`
	Data          map[string]interface{} `json:"data,omitempty"`
	Quantity      *clinical.Quantity     `json:"quantity,omitempty"`
	Tags          []string               `json:"tags"`
	Confidence    float64                `json:"confidence"`
	NeedsReview   bool                   `json:"needs_review,omitempty"`
	ReviewReasons []string               `json:"review_reasons,omitempty"`
	// Review is a person's latest decision: confirmed, corrected or rejected
	Review   string `json:"review,omitempty"`
	SourceID string `json:"source_id"`
}

func viewOf(f clinical.StoredFact) FactView {
	v := FactView{
		FactID: f.FactID, FactType: f.FactType, TS: f.TS.UTC().Format(time.RFC3339), TSSource: f.TSSource,
		RawName: f.RawName, Assertion: f.Assertion, Status: f.Status, Data: f.Data, Quantity: f.Quantity,
		Tags: f.Tags, Confidence: f.Confidence, NeedsReview: f.NeedsReview, ReviewReasons: f.ReviewReasons,
		Review: f.Review, SourceID: f.SourceID,
	}
	if f.Subject != clinical.SubjectPatient {
		v.Subject = f.Subject
	}
	return v
}

func views(facts []clinical.StoredFact) []FactView {
	out := make([]FactView, 0, len(facts))
	for _, f := range facts {
		out = append(out, viewOf(f))
	}
	return out
}

// ---------------------------------------------------------------- list_tags

// ListTagsInput are list_tags arguments
type ListTagsInput struct {
	Axis      string `json:"axis,omitempty" jsonschema:"tag axis prefix, e.g. FACT, ORGAN, MEDCLASS, COND, SYMPTOM, PROC, EVENT, LAB, VITAL, ASSERT, TEMP, SEV, SOCIAL, DEMO, ALLERGEN"`
	Search    string `json:"search,omitempty" jsonschema:"case-insensitive text search over tag IDs, names, definitions and examples"`
	ParentTag string `json:"parent_tag,omitempty" jsonschema:"return all descendants of this tag"`
	Limit     int    `json:"limit,omitempty" jsonschema:"maximum tags to return (1-200, default 50)"`
	Offset    int    `json:"offset,omitempty" jsonschema:"pagination offset"`
}

// TagView is a tag as returned by list_tags
type TagView struct {
	TagID       string   `json:"tag_id"`
	Axis        string   `json:"axis"`
	Category    string   `json:"category,omitempty"`
	DisplayName string   `json:"display_name"`
	Definition  string   `json:"definition,omitempty"`
	Examples    []string `json:"examples,omitempty"`
	ParentTags  []string `json:"parent_tags,omitempty"`
	// Codes are mappings to free external code systems (ATC, ICD-11, LOINC)
	Codes []clinical.CodeMapping `json:"codes,omitempty"`
}

// ListTagsOutput is the list_tags result
type ListTagsOutput struct {
	Tags            []TagView `json:"tags"`
	TotalCount      int       `json:"total_count"`
	HasMore         bool      `json:"has_more"`
	OntologyVersion string    `json:"ontology_version"`
}

// ListTags searches the ontology. It needs no database.
func (t *Tools) ListTags(in ListTagsInput) (*ListTagsOutput, *ToolError) {
	limit := clampLimit(in.Limit, 50, 200)
	var candidates []clinical.Tag
	switch {
	case in.ParentTag != "":
		if !t.ontology.Has(in.ParentTag) {
			return nil, t.invalidTag(in.ParentTag)
		}
		for _, id := range t.ontology.Descendants(in.ParentTag)[1:] {
			tag, _ := t.ontology.Tag(id)
			candidates = append(candidates, tag)
		}
	default:
		candidates = t.ontology.Tags
	}

	axis := strings.ToUpper(strings.TrimSpace(in.Axis))
	search := strings.ToLower(strings.TrimSpace(in.Search))
	var matched []TagView
	for _, tag := range candidates {
		if tag.Deprecated || (axis != "" && tag.Axis != axis) {
			continue
		}
		if search != "" && !tagMatches(tag, search) {
			continue
		}
		matched = append(matched, TagView{
			TagID: tag.ID, Axis: tag.Axis, Category: tag.Category, DisplayName: tag.DisplayName,
			Definition: tag.Definition, Examples: tag.Examples, ParentTags: tag.ParentTags, Codes: t.ontology.Codes(tag.ID),
		})
	}
	sort.Slice(matched, func(i, j int) bool { return matched[i].TagID < matched[j].TagID })

	total := len(matched)
	start := min(max(in.Offset, 0), total)
	end := min(start+limit, total)
	return &ListTagsOutput{
		Tags: append([]TagView{}, matched[start:end]...), TotalCount: total, HasMore: end < total,
		OntologyVersion: t.ontology.Version,
	}, nil
}

func tagMatches(tag clinical.Tag, search string) bool {
	if strings.Contains(strings.ToLower(tag.ID), search) || strings.Contains(strings.ToLower(tag.DisplayName), search) ||
		strings.Contains(strings.ToLower(tag.Definition), search) {
		return true
	}
	for _, list := range [][]string{tag.Examples, tag.Synonyms} {
		for _, s := range list {
			if strings.Contains(strings.ToLower(s), search) {
				return true
			}
		}
	}
	return false
}

// ---------------------------------------------------------------- get_facts

// GetFactsInput are get_facts arguments
type GetFactsInput struct {
	PatientID         string   `json:"patient_id" jsonschema:"patient identifier"`
	FactTypes         []string `json:"fact_types,omitempty" jsonschema:"FACT_* types to include; all when omitted"`
	TagsAny           []string `json:"tags_any,omitempty" jsonschema:"facts with ANY of these tags (each tag includes its descendants)"`
	TagsAll           []string `json:"tags_all,omitempty" jsonschema:"facts with ALL of these tags (each tag includes its descendants)"`
	TagsExclude       []string `json:"tags_exclude,omitempty" jsonschema:"exclude facts with ANY of these tags (each tag includes its descendants)"`
	StartDate         string   `json:"start_date,omitempty" jsonschema:"facts on or after this date (YYYY-MM-DD)"`
	EndDate           string   `json:"end_date,omitempty" jsonschema:"facts on or before this date (YYYY-MM-DD)"`
	MinConfidence     float64  `json:"min_confidence,omitempty" jsonschema:"minimum confidence 0-1"`
	IncludeSuperseded bool     `json:"include_superseded,omitempty" jsonschema:"include facts replaced by later corrections"`
	IncludeHistorical *bool    `json:"include_historical,omitempty" jsonschema:"include TEMP_PAST / ASSERT_HISTORY_OF facts (default true)"`
	IncludeNegated    bool     `json:"include_negated,omitempty" jsonschema:"include facts with assertion absent (denied or negative, e.g. no chest pain); default false"`
	Assertions        []string `json:"assertions,omitempty" jsonschema:"only these polarities: present, absent, possible, unknown (overrides include_negated)"`
	NeedsReview       bool     `json:"needs_review,omitempty" jsonschema:"only facts flagged by a safety-critical rule"`
	OrderBy           string   `json:"order_by,omitempty" jsonschema:"one of: ts DESC (default), ts ASC, confidence DESC, fact_type ASC"`
	IncludeLinks      bool     `json:"include_links,omitempty" jsonschema:"also return the links (graph edges) touching the returned facts"`
	Limit             int      `json:"limit,omitempty" jsonschema:"1-500, default 100"`
	Offset            int      `json:"offset,omitempty" jsonschema:"pagination offset"`
}

// GetFactsOutput is the get_facts result
type GetFactsOutput struct {
	Facts      []FactView `json:"facts"`
	Links      []LinkView `json:"links,omitempty"`
	TotalCount int        `json:"total_count"`
	HasMore    bool       `json:"has_more"`
}

// LinkView is a graph edge "source <link_type> target"
type LinkView struct {
	LinkID       string  `json:"link_id"`
	SourceFactID string  `json:"source_fact_id"`
	LinkType     string  `json:"link_type"`
	Inverse      string  `json:"inverse,omitempty"`
	TargetFactID string  `json:"target_fact_id"`
	Rationale    string  `json:"rationale,omitempty"`
	Confidence   float64 `json:"confidence"`
	Origin       string  `json:"origin"`
}

func (t *Tools) linkView(l clinical.StoredLink) LinkView {
	lt, _ := t.ontology.LinkType(l.Type)
	return LinkView{LinkID: l.LinkID, SourceFactID: l.SourceFactID, LinkType: l.Type, Inverse: lt.Inverse,
		TargetFactID: l.TargetFactID, Rationale: l.Rationale, Confidence: l.Confidence, Origin: l.Origin}
}

// GetFacts queries patient facts with hierarchical tag filters
func (t *Tools) GetFacts(ctx context.Context, tenantID string, in GetFactsInput) (*GetFactsOutput, *ToolError) {
	q, terr := t.factQuery(ctx, tenantID, in.PatientID, in.FactTypes, in.StartDate, in.EndDate)
	if terr != nil {
		return nil, terr
	}
	if in.MinConfidence < 0 || in.MinConfidence > 1 {
		return nil, &ToolError{Code: CodeInvalidArgument, Message: "min_confidence must be between 0 and 1"}
	}
	switch in.OrderBy {
	case "", "ts DESC", "ts ASC", "confidence DESC", "fact_type ASC":
	default:
		return nil, &ToolError{Code: CodeInvalidArgument, Message: "invalid order_by"}
	}

	var err *ToolError
	if q.TagsAny, err = t.expandTags(in.TagsAny); err != nil {
		return nil, err
	}
	if q.TagsExclude, err = t.expandTags(in.TagsExclude); err != nil {
		return nil, err
	}
	for _, tag := range in.TagsAll {
		group, err := t.expandTags([]string{tag})
		if err != nil {
			return nil, err
		}
		q.TagsAllGroups = append(q.TagsAllGroups, group)
	}
	q.MinConfidence = in.MinConfidence
	q.IncludeSuperseded = in.IncludeSuperseded
	q.ExcludeHistorical = in.IncludeHistorical != nil && !*in.IncludeHistorical
	q.IncludeNegated = in.IncludeNegated
	for _, a := range in.Assertions {
		norm := clinical.NormalizeAssertion(a)
		if norm == "" {
			return nil, &ToolError{Code: CodeInvalidArgument, Message: "assertions must be present, absent, possible or unknown"}
		}
		q.Assertions = append(q.Assertions, norm)
	}
	q.NeedsReviewOnly = in.NeedsReview
	q.OrderBy = in.OrderBy
	q.Limit = clampLimit(in.Limit, 100, 500)
	q.Offset = max(in.Offset, 0)

	facts, total, qerr := t.facts.QueryFacts(ctx, q)
	if qerr != nil {
		return nil, dbError(qerr)
	}
	out := &GetFactsOutput{Facts: views(facts), TotalCount: total, HasMore: q.Offset+len(facts) < total}
	if in.IncludeLinks {
		ids := make([]string, 0, len(facts))
		for _, f := range facts {
			ids = append(ids, f.FactID)
		}
		links, err := t.facts.LinksFor(ctx, tenantID, in.PatientID, ids)
		if err != nil {
			return nil, dbError(err)
		}
		out.Links = []LinkView{}
		for _, l := range links {
			out.Links = append(out.Links, t.linkView(l))
		}
	}
	return out, nil
}

// ---------------------------------------------------------------- get_related_facts

// GetRelatedFactsInput are get_related_facts arguments
type GetRelatedFactsInput struct {
	PatientID string   `json:"patient_id" jsonschema:"patient identifier"`
	FactID    string   `json:"fact_id" jsonschema:"fact to start from (a fact_id from get_facts)"`
	LinkTypes []string `json:"link_types,omitempty" jsonschema:"only follow these link types (canonical names, e.g. indicated_for, caution_due_to, manifested_by)"`
	Direction string   `json:"direction,omitempty" jsonschema:"both (default), outgoing or incoming"`
	Depth     int      `json:"depth,omitempty" jsonschema:"hops to follow, 1-3 (default 1)"`
}

// GetRelatedFactsOutput is the subgraph around a fact
type GetRelatedFactsOutput struct {
	Root      string     `json:"root_fact_id"`
	Facts     []FactView `json:"facts"`
	Links     []LinkView `json:"links"`
	Truncated bool       `json:"truncated"`
}

// relatedFactsLimit caps nodes returned by get_related_facts
const relatedFactsLimit = 200

// GetRelatedFacts walks the fact graph breadth-first from one fact
func (t *Tools) GetRelatedFacts(ctx context.Context, tenantID string, in GetRelatedFactsInput) (*GetRelatedFactsOutput, *ToolError) {
	if terr := t.requirePatient(ctx, tenantID, in.PatientID); terr != nil {
		return nil, terr
	}
	depth := in.Depth
	if depth == 0 {
		depth = 1
	}
	if depth < 1 || depth > 3 {
		return nil, &ToolError{Code: CodeInvalidArgument, Message: "depth must be 1-3"}
	}
	direction := in.Direction
	if direction == "" {
		direction = "both"
	}
	if direction != "both" && direction != "outgoing" && direction != "incoming" {
		return nil, &ToolError{Code: CodeInvalidArgument, Message: "direction must be both, outgoing or incoming"}
	}
	allowed := map[string]bool{}
	for _, lt := range in.LinkTypes {
		if _, ok := t.ontology.LinkType(lt); !ok {
			return nil, &ToolError{Code: CodeInvalidArgument, Message: fmt.Sprintf("unknown link type %q", lt),
				Details: map[string]interface{}{"link_types": t.linkTypeNames()}}
		}
		allowed[lt] = true
	}

	root, err := t.facts.FactsByID(ctx, tenantID, in.PatientID, []string{in.FactID})
	if err != nil {
		return nil, dbError(err)
	}
	if len(root) == 0 {
		return nil, &ToolError{Code: CodeFactNotFound, Message: "fact_id not found for this patient"}
	}

	visited := map[string]bool{in.FactID: true}
	order := []string{in.FactID}
	frontier := []string{in.FactID}
	seenLinks := map[string]bool{}
	out := &GetRelatedFactsOutput{Root: in.FactID, Links: []LinkView{}}
	for hop := 0; hop < depth && len(frontier) > 0 && !out.Truncated; hop++ {
		links, err := t.facts.LinksFor(ctx, tenantID, in.PatientID, frontier)
		if err != nil {
			return nil, dbError(err)
		}
		inFrontier := map[string]bool{}
		for _, id := range frontier {
			inFrontier[id] = true
		}
		var next []string
		for _, l := range links {
			if len(allowed) > 0 && !allowed[l.Type] {
				continue
			}
			var neighbor string
			switch {
			case inFrontier[l.SourceFactID] && direction != "incoming":
				neighbor = l.TargetFactID
			case inFrontier[l.TargetFactID] && direction != "outgoing":
				neighbor = l.SourceFactID
			default:
				continue
			}
			if !seenLinks[l.LinkID] {
				seenLinks[l.LinkID] = true
				out.Links = append(out.Links, t.linkView(l))
			}
			if !visited[neighbor] {
				if len(order) >= relatedFactsLimit {
					out.Truncated = true
					break
				}
				visited[neighbor] = true
				order = append(order, neighbor)
				next = append(next, neighbor)
			}
		}
		frontier = next
	}

	facts, err := t.facts.FactsByID(ctx, tenantID, in.PatientID, order)
	if err != nil {
		return nil, dbError(err)
	}
	out.Facts = views(facts)
	return out, nil
}

func (t *Tools) linkTypeNames() []string {
	names := make([]string, 0, len(t.ontology.LinkTypes))
	for _, l := range t.ontology.LinkTypes {
		names = append(names, l.Type)
	}
	return names
}

// ---------------------------------------------------------------- get_timeline

// GetTimelineInput are get_timeline arguments
type GetTimelineInput struct {
	PatientID    string   `json:"patient_id" jsonschema:"patient identifier"`
	OrganSystems []string `json:"organ_systems,omitempty" jsonschema:"ORGAN_* tags to include"`
	FactTypes    []string `json:"fact_types,omitempty" jsonschema:"FACT_* types to include"`
	StartDate    string   `json:"start_date,omitempty" jsonschema:"timeline start (YYYY-MM-DD)"`
	EndDate      string   `json:"end_date,omitempty" jsonschema:"timeline end (YYYY-MM-DD)"`
	GroupBy      string   `json:"group_by,omitempty" jsonschema:"day, week, month, year or none (default none: grouped by day)"`
}

// TimelineEvent is one fact on the timeline
type TimelineEvent struct {
	FactID   string `json:"fact_id"`
	FactType string `json:"fact_type"`
	TS       string `json:"ts"`
	// TSSource received marks undated facts placed at the time NoEMR received them
	TSSource    string   `json:"ts_source"`
	RawName     string   `json:"raw_name"`
	Assertion   string   `json:"assertion"`
	Status      string   `json:"status,omitempty"`
	Tags        []string `json:"tags"`
	NeedsReview bool     `json:"needs_review,omitempty"`
}

// TimelineBucket groups events by period
type TimelineBucket struct {
	Date   string          `json:"date"`
	Events []TimelineEvent `json:"events"`
}

// GetTimelineOutput is the get_timeline result
type GetTimelineOutput struct {
	Timeline   []TimelineBucket  `json:"timeline"`
	DateRange  map[string]string `json:"date_range"`
	TotalCount int               `json:"total_count"`
	Truncated  bool              `json:"truncated"`
}

// timelineLimit caps events per timeline call
const timelineLimit = 500

// GetTimeline returns facts in chronological order grouped by period
func (t *Tools) GetTimeline(ctx context.Context, tenantID string, in GetTimelineInput) (*GetTimelineOutput, *ToolError) {
	q, terr := t.factQuery(ctx, tenantID, in.PatientID, in.FactTypes, in.StartDate, in.EndDate)
	if terr != nil {
		return nil, terr
	}
	for _, organ := range in.OrganSystems {
		if !strings.HasPrefix(organ, "ORGAN_") {
			return nil, t.invalidTag(organ)
		}
	}
	organs, err := t.expandTags(in.OrganSystems)
	if err != nil {
		return nil, err
	}
	q.TagsAny = organs
	q.OrderBy = "ts ASC"
	q.Limit = timelineLimit

	periodKey, perr := periodFunc(in.GroupBy)
	if perr != nil {
		return nil, perr
	}

	facts, total, qerr := t.facts.QueryFacts(ctx, q)
	if qerr != nil {
		return nil, dbError(qerr)
	}

	out := &GetTimelineOutput{Timeline: []TimelineBucket{}, DateRange: map[string]string{}, TotalCount: total, Truncated: total > len(facts)}
	for _, f := range facts {
		key := periodKey(f.TS.UTC())
		if n := len(out.Timeline); n == 0 || out.Timeline[n-1].Date != key {
			out.Timeline = append(out.Timeline, TimelineBucket{Date: key})
		}
		b := &out.Timeline[len(out.Timeline)-1]
		b.Events = append(b.Events, TimelineEvent{FactID: f.FactID, FactType: f.FactType, TS: f.TS.UTC().Format(time.RFC3339),
			TSSource: f.TSSource, RawName: f.RawName, Assertion: f.Assertion, Status: f.Status, Tags: f.Tags, NeedsReview: f.NeedsReview})
	}
	if len(facts) > 0 {
		out.DateRange["start"] = facts[0].TS.UTC().Format("2006-01-02")
		out.DateRange["end"] = facts[len(facts)-1].TS.UTC().Format("2006-01-02")
	}
	return out, nil
}

func periodFunc(groupBy string) (func(time.Time) string, *ToolError) {
	switch groupBy {
	case "", "none", "day":
		return func(t time.Time) string { return t.Format("2006-01-02") }, nil
	case "week":
		return func(t time.Time) string {
			start := t.AddDate(0, 0, -((int(t.Weekday()) + 6) % 7))
			return start.Format("2006-01-02")
		}, nil
	case "month":
		return func(t time.Time) string { return t.Format("2006-01") }, nil
	case "year":
		return func(t time.Time) string { return t.Format("2006") }, nil
	}
	return nil, &ToolError{Code: CodeInvalidArgument, Message: "group_by must be one of day, week, month, year, none"}
}

// ---------------------------------------------------------------- get_patient_summary

// Summary sections
var defaultSections = []string{"conditions", "possible_conditions", "medications", "allergies", "recent_labs"}

// Allergy status values: recorded (at least one current allergy), none_known (the
// latest allergy statement is a negative one, e.g. NKDA), not_recorded (nothing on file)
const (
	AllergyRecorded    = "recorded"
	AllergyNoneKnown   = "none_known"
	AllergyNotRecorded = "not_recorded"
)

var sectionFactTypes = map[string]string{
	"recent_labs":    "FACT_LAB",
	"recent_vitals":  "FACT_VITAL",
	"procedures":     "FACT_PROCEDURE",
	"family_history": "FACT_FAMILY_HISTORY",
	"social_history": "FACT_SOCIAL_HISTORY",
	"immunizations":  "FACT_IMMUNIZATION",
}

// GetPatientSummaryInput are get_patient_summary arguments
type GetPatientSummaryInput struct {
	PatientID       string   `json:"patient_id" jsonschema:"patient identifier"`
	Sections        []string `json:"sections,omitempty" jsonschema:"conditions, possible_conditions, medications, allergies, recent_labs, recent_vitals, procedures, family_history, social_history, immunizations (default: conditions, possible_conditions, medications, allergies, recent_labs)"`
	LabLookbackDays int      `json:"lab_lookback_days,omitempty" jsonschema:"days of labs and vitals to include (default 90)"`
}

// GetPatientSummaryOutput is the get_patient_summary result; only requested sections are set
type GetPatientSummaryOutput struct {
	PatientID          string                `json:"patient_id"`
	SummaryGeneratedAt string                `json:"summary_generated_at"`
	Sections           map[string][]FactView `json:"sections"`
	// AllergyStatus is recorded, none_known or not_recorded. not_recorded means
	// nobody has asked: it is not evidence of no allergies.
	AllergyStatus string `json:"allergy_status"`
	// NeedsReview lists current facts that failed a safety-critical rule (missing dose, unit, ...)
	NeedsReview []FactView `json:"needs_review"`
}

// GetPatientSummary returns current state from the derived views plus recent observations
func (t *Tools) GetPatientSummary(ctx context.Context, tenantID string, in GetPatientSummaryInput) (*GetPatientSummaryOutput, *ToolError) {
	if terr := t.requirePatient(ctx, tenantID, in.PatientID); terr != nil {
		return nil, terr
	}
	sections := in.Sections
	if len(sections) == 0 {
		sections = defaultSections
	}
	lookback := in.LabLookbackDays
	if lookback <= 0 {
		lookback = 90
	}

	out := &GetPatientSummaryOutput{PatientID: in.PatientID, SummaryGeneratedAt: t.now().UTC().Format(time.RFC3339), Sections: map[string][]FactView{}}
	for _, section := range sections {
		var (
			facts []clinical.StoredFact
			err   error
		)
		switch section {
		case "conditions":
			facts, err = t.facts.ActiveConditions(ctx, tenantID, in.PatientID)
		case "medications":
			facts, err = t.facts.CurrentMedications(ctx, tenantID, in.PatientID)
		case "allergies":
			facts, err = t.facts.Allergies(ctx, tenantID, in.PatientID)
		case "possible_conditions":
			facts, _, err = t.facts.QueryFacts(ctx, clinical.FactQuery{TenantID: tenantID, PatientID: in.PatientID,
				FactTypes: []string{"FACT_CONDITION"}, Assertions: []string{clinical.AssertionPossible}, Limit: 50})
		default:
			factType, ok := sectionFactTypes[section]
			if !ok {
				return nil, &ToolError{Code: CodeInvalidArgument, Message: "unknown section " + section}
			}
			q := clinical.FactQuery{TenantID: tenantID, PatientID: in.PatientID, FactTypes: []string{factType}, Limit: 50}
			if section == "recent_labs" || section == "recent_vitals" {
				start := t.now().AddDate(0, 0, -lookback)
				q.Start = &start
			}
			facts, _, err = t.facts.QueryFacts(ctx, q)
		}
		if err != nil {
			return nil, dbError(err)
		}
		out.Sections[section] = views(facts)
	}

	status, terr := t.allergyStatus(ctx, tenantID, in.PatientID)
	if terr != nil {
		return nil, terr
	}
	out.AllergyStatus = status
	flagged, _, err := t.facts.QueryFacts(ctx, clinical.FactQuery{TenantID: tenantID, PatientID: in.PatientID,
		NeedsReviewOnly: true, Limit: 50})
	if err != nil {
		return nil, dbError(err)
	}
	out.NeedsReview = views(flagged)
	return out, nil
}

// allergyStatus distinguishes "allergic to X", "no known allergies" and "never asked"
func (t *Tools) allergyStatus(ctx context.Context, tenantID, patientID string) (string, *ToolError) {
	current, err := t.facts.Allergies(ctx, tenantID, patientID)
	if err != nil {
		return "", dbError(err)
	}
	if len(current) > 0 {
		return AllergyRecorded, nil
	}
	_, negatives, err := t.facts.QueryFacts(ctx, clinical.FactQuery{TenantID: tenantID, PatientID: patientID,
		FactTypes: []string{"FACT_ALLERGY"}, Assertions: []string{clinical.AssertionAbsent}, Limit: 1})
	if err != nil {
		return "", dbError(err)
	}
	if negatives > 0 {
		return AllergyNoneKnown, nil
	}
	return AllergyNotRecorded, nil
}

// ---------------------------------------------------------------- shared helpers

var datePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

func (t *Tools) factQuery(ctx context.Context, tenantID, patientID string, factTypes []string, startDate, endDate string) (clinical.FactQuery, *ToolError) {
	q := clinical.FactQuery{TenantID: tenantID, PatientID: patientID}
	if terr := t.requirePatient(ctx, tenantID, patientID); terr != nil {
		return q, terr
	}
	for _, ft := range factTypes {
		if !t.ontology.IsFactType(ft) {
			return q, t.invalidTag(ft)
		}
	}
	q.FactTypes = factTypes

	start, terr := parseDate("start_date", startDate)
	if terr != nil {
		return q, terr
	}
	end, terr := parseDate("end_date", endDate)
	if terr != nil {
		return q, terr
	}
	if end != nil {
		endOfDay := end.Add(24*time.Hour - time.Nanosecond)
		end = &endOfDay
	}
	if start != nil && end != nil && start.After(*end) {
		return q, &ToolError{Code: CodeInvalidDateRange, Message: "start_date is after end_date"}
	}
	q.Start, q.End = start, end
	return q, nil
}

func parseDate(field, value string) (*time.Time, *ToolError) {
	if value == "" {
		return nil, nil
	}
	if !datePattern.MatchString(value) {
		return nil, &ToolError{Code: CodeInvalidArgument, Message: field + " must be YYYY-MM-DD"}
	}
	d, err := time.Parse("2006-01-02", value)
	if err != nil {
		return nil, &ToolError{Code: CodeInvalidArgument, Message: field + " is not a valid date"}
	}
	return &d, nil
}

func (t *Tools) requirePatient(ctx context.Context, tenantID, patientID string) *ToolError {
	if strings.TrimSpace(patientID) == "" {
		return &ToolError{Code: CodeInvalidArgument, Message: "patient_id is required"}
	}
	exists, err := t.patients.Exists(ctx, tenantID, patientID)
	if err != nil {
		return dbError(err)
	}
	if !exists {
		return &ToolError{Code: CodePatientNotFound, Message: "no patient with this id for the authenticated tenant"}
	}
	return nil
}

// expandTags validates tags and expands each to itself plus its descendants
func (t *Tools) expandTags(tags []string) ([]string, *ToolError) {
	var out []string
	seen := map[string]bool{}
	for _, tag := range tags {
		if !t.ontology.Has(tag) {
			return nil, t.invalidTag(tag)
		}
		for _, d := range t.ontology.Descendants(tag) {
			if !seen[d] {
				seen[d] = true
				out = append(out, d)
			}
		}
	}
	return out, nil
}

func (t *Tools) invalidTag(tag string) *ToolError {
	return &ToolError{
		Code:    CodeInvalidTag,
		Message: fmt.Sprintf("tag %q is not in the canonical ontology", tag),
		Details: map[string]interface{}{"provided_tag": tag, "suggestions": t.ontology.Suggest(tag, 5)},
	}
}

func dbError(err error) *ToolError {
	var te *ToolError
	if errors.As(err, &te) {
		return te
	}
	logger.Error("mcp tool database error", zap.Error(err))
	return &ToolError{Code: CodeDatabaseError, Message: "database query failed"}
}

func clampLimit(v, def, maxV int) int {
	if v <= 0 {
		return def
	}
	return min(v, maxV)
}
