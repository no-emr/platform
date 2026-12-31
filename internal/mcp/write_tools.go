package mcp

import (
	"context"
	"errors"
	"strings"

	"github.com/no-emr/platform/internal/access"
	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/ingest"
)

// Additional error codes for write tools
const (
	CodeForbidden    = "FORBIDDEN"
	CodeInvalidFact  = "INVALID_FACT"
	CodeConflict     = "CONFLICT"
	CodeFactNotFound = "FACT_NOT_FOUND"
	CodeLinkNotFound = "LINK_NOT_FOUND"
	CodeInvalidLink  = "INVALID_LINK"
)

// Writer is the write surface the MCP write tools use (implemented by ingest.WriteService)
type Writer interface {
	RecordFacts(ctx context.Context, tenantID, patientID string, actor ingest.Actor, documentType, label, idempotencyKey string, facts []clinical.Fact) (*ingest.RecordResult, error)
	CorrectFact(ctx context.Context, tenantID, patientID string, actor ingest.Actor, factID string, replacement clinical.Fact, reason string) (*ingest.RecordResult, error)
	LinkFacts(ctx context.Context, tenantID, patientID string, actor ingest.Actor, sourceFactID, targetFactID, linkType, rationale string, confidence float64) (string, error)
	RetractLink(ctx context.Context, tenantID, patientID string, actor ingest.Actor, linkID, reason string) error
}

// WithWriter enables the write tools
func (t *Tools) WithWriter(w Writer) *Tools {
	t.writer = w
	return t
}

// LinkInput is a link from the new fact to an existing fact
type LinkInput struct {
	TargetFactID string  `json:"target_fact_id" jsonschema:"existing fact_id of the same patient"`
	Relationship string  `json:"relationship" jsonschema:"fact link type, e.g. indicated_for, caution_due_to, manifested_by (inverse names accepted)"`
	Rationale    string  `json:"rationale,omitempty" jsonschema:"why, in a few words"`
	Confidence   float64 `json:"confidence,omitempty" jsonschema:"0-1, defaults to the fact's confidence"`
}

// RecordFactInput are record_fact arguments
type RecordFactInput struct {
	PatientID  string                 `json:"patient_id" jsonschema:"patient identifier"`
	FactType   string                 `json:"fact_type" jsonschema:"FACT_* type"`
	RawName    string                 `json:"raw_name" jsonschema:"the statement as given (original wording, any language)"`
	Assertion  string                 `json:"assertion" jsonschema:"polarity: present, absent (denied/negative, e.g. no known drug allergies), possible (suspected, rule out) or unknown"`
	Subject    string                 `json:"subject,omitempty" jsonschema:"patient (default) or family"`
	Status     string                 `json:"status,omitempty" jsonschema:"medications: active, stopped, on_hold, completed, unknown; conditions: active, resolved, remission, unknown; allergies: active, resolved, unknown"`
	Data       map[string]interface{} `json:"data,omitempty" jsonschema:"type-specific fields (drug_name_raw, drug_name_inn, dose_value, dose_unit, frequency; test_name, value, unit; allergen, reaction)"`
	Tags       []string               `json:"tags" jsonschema:"canonical tags; every tag must exist (see list_tags)"`
	Confidence float64                `json:"confidence" jsonschema:"0-1 certainty of the statement"`
	Date       string                 `json:"date,omitempty" jsonschema:"when it happened (YYYY-MM-DD); without it the fact is dated now with ts_source received"`
	Links      []LinkInput            `json:"links,omitempty" jsonschema:"links from this fact to existing facts"`
	Note       string                 `json:"note,omitempty" jsonschema:"why this is being recorded (stored with the source)"`
	// IdempotencyKey makes a retried call return the first result instead of storing the fact twice
	IdempotencyKey string `json:"idempotency_key,omitempty" jsonschema:"client-chosen key (max 200 chars); repeating it returns the original result instead of storing again"`
}

// RecordFactOutput is the record_fact result
type RecordFactOutput struct {
	FactID      string `json:"fact_id"`
	SourceID    string `json:"source_id"`
	LinksStored int    `json:"links_stored"`
	Replayed    bool   `json:"replayed,omitempty"`
}

// RecordFact appends one fact (with optional links to existing facts)
func (t *Tools) RecordFact(ctx context.Context, s Session, in RecordFactInput) (*RecordFactOutput, *ToolError) {
	if terr := t.requirePatient(ctx, s.TenantID, in.PatientID); terr != nil {
		return nil, terr
	}
	data := in.Data
	if in.Date != "" {
		if _, terr := parseDate("date", in.Date); terr != nil {
			return nil, terr
		}
		if data == nil {
			data = map[string]interface{}{}
		}
		data["date"] = in.Date
	}
	fact := clinical.Fact{ID: "new", FactType: in.FactType, RawName: strings.TrimSpace(in.RawName), Data: data,
		Tags: in.Tags, Confidence: in.Confidence, Assertion: in.Assertion, Subject: in.Subject, Status: in.Status}
	for _, l := range in.Links {
		fact.Links = append(fact.Links, clinical.FactLink{Target: l.TargetFactID, Relationship: l.Relationship,
			Rationale: l.Rationale, Confidence: l.Confidence})
	}
	result, err := t.writer.RecordFacts(ctx, s.TenantID, in.PatientID, s.Actor(), ingest.DocAgentEntry, in.Note, in.IdempotencyKey, []clinical.Fact{fact})
	if err != nil {
		return nil, writeError(err)
	}
	if len(result.FactIDs) == 0 {
		return nil, &ToolError{Code: CodeConflict, Message: "the idempotency key belongs to a write that stored no facts"}
	}
	return &RecordFactOutput{FactID: result.FactIDs[0], SourceID: result.SourceID, LinksStored: result.LinksStored, Replayed: result.Replayed}, nil
}

// CorrectFactInput are correct_fact arguments; omitted fields keep the original value
type CorrectFactInput struct {
	PatientID  string                 `json:"patient_id" jsonschema:"patient identifier"`
	FactID     string                 `json:"fact_id" jsonschema:"the current (latest) version of the fact to correct"`
	Reason     string                 `json:"reason" jsonschema:"why the fact is wrong"`
	RawName    string                 `json:"raw_name,omitempty" jsonschema:"corrected statement"`
	Assertion  string                 `json:"assertion,omitempty" jsonschema:"corrected polarity: present, absent, possible or unknown"`
	Subject    string                 `json:"subject,omitempty" jsonschema:"corrected subject: patient or family"`
	Status     string                 `json:"status,omitempty" jsonschema:"corrected clinical status (medications, conditions, allergies)"`
	Data       map[string]interface{} `json:"data,omitempty" jsonschema:"corrected data; replaces the original data object when given"`
	Tags       []string               `json:"tags,omitempty" jsonschema:"corrected tags; replaces the original tags when given"`
	Confidence float64                `json:"confidence,omitempty" jsonschema:"corrected confidence 0-1"`
}

// CorrectFactOutput is the correct_fact result
type CorrectFactOutput struct {
	FactID       string `json:"fact_id"`
	SupersededID string `json:"superseded_fact_id"`
	SourceID     string `json:"source_id"`
}

// CorrectFact stores a new version of a fact; the original stays and links follow the new version
func (t *Tools) CorrectFact(ctx context.Context, s Session, in CorrectFactInput) (*CorrectFactOutput, *ToolError) {
	if terr := t.requirePatient(ctx, s.TenantID, in.PatientID); terr != nil {
		return nil, terr
	}
	// Fields not given keep the original's (ingest.WriteService.CorrectFact)
	replacement := clinical.Fact{RawName: in.RawName, Data: in.Data, Tags: in.Tags, Confidence: in.Confidence,
		Assertion: in.Assertion, Subject: in.Subject, Status: in.Status}
	result, err := t.writer.CorrectFact(ctx, s.TenantID, in.PatientID, s.Actor(), in.FactID, replacement, in.Reason)
	if errors.Is(err, ingest.ErrNotFound) {
		return nil, &ToolError{Code: CodeFactNotFound, Message: "fact_id not found for this patient"}
	}
	if err != nil {
		return nil, writeError(err)
	}
	return &CorrectFactOutput{FactID: result.FactIDs[0], SupersededID: in.FactID, SourceID: result.SourceID}, nil
}

// LinkFactsInput are link_facts arguments
type LinkFactsInput struct {
	PatientID    string  `json:"patient_id" jsonschema:"patient identifier"`
	SourceFactID string  `json:"source_fact_id" jsonschema:"fact the link starts from"`
	TargetFactID string  `json:"target_fact_id" jsonschema:"fact the link points to"`
	LinkType     string  `json:"link_type" jsonschema:"fact link type (inverse names accepted and flipped)"`
	Rationale    string  `json:"rationale,omitempty" jsonschema:"why, in a few words"`
	Confidence   float64 `json:"confidence,omitempty" jsonschema:"0-1, default 1"`
}

// LinkFacts adds a typed link between two existing facts
func (t *Tools) LinkFacts(ctx context.Context, s Session, in LinkFactsInput) (map[string]string, *ToolError) {
	if terr := t.requirePatient(ctx, s.TenantID, in.PatientID); terr != nil {
		return nil, terr
	}
	linkID, err := t.writer.LinkFacts(ctx, s.TenantID, in.PatientID, s.Actor(), in.SourceFactID, in.TargetFactID, in.LinkType, in.Rationale, in.Confidence)
	if err != nil {
		return nil, writeError(err)
	}
	return map[string]string{"link_id": linkID}, nil
}

// RetractLinkInput are retract_link arguments
type RetractLinkInput struct {
	PatientID string `json:"patient_id" jsonschema:"patient identifier"`
	LinkID    string `json:"link_id" jsonschema:"link to retract (from get_related_facts or get_facts include_links)"`
	Reason    string `json:"reason" jsonschema:"why the link does not hold"`
}

// RetractLink records that a link no longer holds
func (t *Tools) RetractLink(ctx context.Context, s Session, in RetractLinkInput) (map[string]string, *ToolError) {
	if terr := t.requirePatient(ctx, s.TenantID, in.PatientID); terr != nil {
		return nil, terr
	}
	if strings.TrimSpace(in.Reason) == "" {
		return nil, &ToolError{Code: CodeInvalidArgument, Message: "reason is required"}
	}
	if err := t.writer.RetractLink(ctx, s.TenantID, in.PatientID, s.Actor(), in.LinkID, in.Reason); err != nil {
		if errors.Is(err, ingest.ErrNotFound) {
			return nil, &ToolError{Code: CodeLinkNotFound, Message: "link_id not found for this patient"}
		}
		return nil, writeError(err)
	}
	return map[string]string{"retracted_link_id": in.LinkID}, nil
}

func registerWriteTools(r registrar) {
	tools := r.tools
	addTool(r, access.ActionWrite, "record_fact",
		"Append one clinical fact to a patient's record, with optional links to existing facts. assertion is required: record \"no known drug allergies\" as FACT_ALLERGY with assertion absent, never as an allergy. Tags, fact type, link types and the safety rules (allergies need allergen and reaction, high-alert medications need a dose, renal labs need a numeric value and unit) are validated strictly; nothing is stored if anything is invalid. Pass idempotency_key to make retries safe. Recorded with origin agent (or clinician for clinician credentials).",
		func(ctx context.Context, s Session, in RecordFactInput) (any, *ToolError) {
			return tools.RecordFact(ctx, s, in)
		})
	addTool(r, access.ActionWrite, "correct_fact",
		"Correct a fact by storing a new version that supersedes it. The original is kept for audit; links move to the new version. Omitted fields keep their original values. Only the latest version can be corrected.",
		func(ctx context.Context, s Session, in CorrectFactInput) (any, *ToolError) {
			return tools.CorrectFact(ctx, s, in)
		})
	addTool(r, access.ActionWrite, "link_facts",
		"Add a typed link between two existing facts of a patient (e.g. a medication indicated_for a condition). Link types and allowed fact types come from the ontology. Re-adding an existing link returns it.",
		func(ctx context.Context, s Session, in LinkFactsInput) (any, *ToolError) {
			return tools.LinkFacts(ctx, s, in)
		})
	addTool(r, access.ActionWrite, "retract_link",
		"Retract a link that does not hold. The link stays in the audit trail but no longer appears in queries.",
		func(ctx context.Context, s Session, in RetractLinkInput) (any, *ToolError) {
			return tools.RetractLink(ctx, s, in)
		})
}

// writeError maps write service errors to tool errors
func writeError(err error) *ToolError {
	var verr *ingest.ValidationError
	switch {
	case errors.As(err, &verr):
		code := CodeInvalidFact
		details := map[string]interface{}{"problems": verr.Problems}
		if len(verr.UnknownTags) > 0 {
			code = CodeInvalidTag
			details["unknown_tags"] = verr.UnknownTags
			details["suggestions"] = verr.Suggestions
		} else if verr.InvalidLink {
			code = CodeInvalidLink
			details["unknown_link_types"] = verr.UnknownLinks
		}
		return &ToolError{Code: code, Message: verr.Error(), Details: details}
	case errors.Is(err, ingest.ErrNotFound):
		return &ToolError{Code: CodeFactNotFound, Message: "fact not found for this patient"}
	case errors.Is(err, ingest.ErrConflict):
		return &ToolError{Code: CodeConflict, Message: err.Error()}
	}
	return dbError(err)
}
