package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/outbox"
	"github.com/no-emr/platform/pkg/db"
	"github.com/no-emr/platform/pkg/events"
	"github.com/no-emr/platform/pkg/models"
)

// Origins of facts and links written outside the extraction pipeline
const (
	OriginAgent     = "agent"
	OriginClinician = "clinician"
	OriginAPI       = "api"
)

// maxFactsPerWrite bounds one structured write
const maxFactsPerWrite = 200

// ErrConflict is returned when a write conflicts with the record (e.g. correcting a superseded fact)
var ErrConflict = errors.New("ingest: conflict")

// Actor identifies who writes: an API key or token ID (never PHI) and the origin it maps to
type Actor struct {
	ID     string
	Origin string
}

// ValidationError lists why a structured write was refused
type ValidationError struct {
	Problems     []string
	UnknownTags  []string
	Suggestions  map[string][]string
	UnknownLinks []string
	// InvalidLink is set when a link (not a fact) failed validation
	InvalidLink bool
	// ReviewReasons are safety-critical rules the facts failed (codes, no clinical content)
	ReviewReasons []string
}

func (e *ValidationError) Error() string {
	return "ingest: invalid facts: " + strings.Join(e.Problems, "; ")
}

// WriteStore is the fact store surface the write service needs
type WriteStore interface {
	clinical.FactStore
	GetLink(ctx context.Context, tenantID, patientID, linkID string) (*clinical.RawLink, error)
	IsSuperseded(ctx context.Context, tenantID, factID string) (bool, error)
}

// WriteService validates and stores facts and links written by agents,
// clinicians and integrations. Validation is strict: any unknown tag, invalid
// fact or invalid link refuses the whole write. Every write emits an event
// (pkg/events) in its own transaction.
type WriteService struct {
	db       db.DB
	sources  *Store
	writer   *Writer
	facts    WriteStore
	ontology *clinical.Ontology
	now      func() time.Time
}

// WithSealer encrypts the payloads and labels the service records
func (s *WriteService) WithSealer(sealer Sealer) *WriteService {
	s.sources.WithSealer(sealer)
	s.writer.WithSealer(sealer)
	return s
}

// NewWriteService creates the write service
func NewWriteService(database db.DB, facts WriteStore, ontology *clinical.Ontology) *WriteService {
	return &WriteService{
		db: database, sources: NewStore(database), writer: NewWriter(database, facts),
		facts: facts, ontology: ontology, now: time.Now,
	}
}

// RecordResult describes a committed write
type RecordResult struct {
	SourceID string `json:"source_id"`
	// FactIDs are the stored fact IDs in request order
	FactIDs []string `json:"fact_ids"`
	// ByLocalID maps request ids (e.g. acn_med_001) to stored fact IDs
	ByLocalID   map[string]string `json:"by_local_id,omitempty"`
	LinksStored int               `json:"links_stored"`
	// Replayed is set when the idempotency key matched an earlier write; nothing new was stored
	Replayed bool `json:"replayed,omitempty"`
}

// maxIdempotencyKey bounds caller-supplied idempotency keys
const maxIdempotencyKey = 200

// idempotencyPrefix namespaces fact-write keys apart from document upload keys ("idem:")
const idempotencyPrefix = "idem:facts:"

// RecordFacts validates and stores new facts. Links may target another fact in
// the request by its id or an existing fact of the patient by its fact_id.
// A non-empty idempotencyKey makes retries safe: a repeated key returns the
// result of the first write instead of storing the facts again.
func (s *WriteService) RecordFacts(ctx context.Context, tenantID, patientID string, actor Actor, documentType, label, idempotencyKey string, facts []clinical.Fact) (*RecordResult, error) {
	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if len(idempotencyKey) > maxIdempotencyKey {
		return nil, &ValidationError{Problems: []string{fmt.Sprintf("idempotency key longer than %d characters", maxIdempotencyKey)}}
	}
	if idempotencyKey != "" {
		if result, err := s.replay(ctx, tenantID, patientID, documentType, idempotencyKey); result != nil || err != nil {
			return result, err
		}
	}
	if len(facts) == 0 || len(facts) > maxFactsPerWrite {
		return nil, &ValidationError{Problems: []string{fmt.Sprintf("between 1 and %d facts required", maxFactsPerWrite)}}
	}
	ex := &clinical.Extraction{SourceType: documentType, Facts: facts}
	refs, err := s.existingRefs(ctx, tenantID, patientID, ex)
	if err != nil {
		return nil, err
	}
	outcome, verr := s.prepareStrict(ex, refs, actor)
	if verr != nil {
		return nil, verr
	}
	return s.commit(ctx, tenantID, patientID, actor, documentType, label, idempotencyKey, facts, outcome,
		func(tx db.Tx, sourceID string, factIDs []string) error {
			return emit(ctx, tx, tenantID, &events.FactsRecorded{
				Envelope: s.envelope(events.TypeFactsRecorded, tenantID), Change: change(patientID, actor),
				SourceID: sourceID, FactIDs: factIDs, LinksStored: len(outcome.Links),
			})
		})
}

// sourceChannel is the channel recorded on sources written by the write service
func sourceChannel(documentType string) models.ChannelType {
	if documentType == DocAgentEntry {
		return "mcp"
	}
	return "api"
}

// replay returns the result of an earlier write with the same idempotency key, or nil when there is none
func (s *WriteService) replay(ctx context.Context, tenantID, patientID, documentType, key string) (*RecordResult, error) {
	src, err := s.sources.FindByChannelMessage(ctx, tenantID, sourceChannel(documentType), idempotencyPrefix+key)
	if err != nil || src == nil {
		return nil, err
	}
	if src.PatientID != patientID {
		return nil, fmt.Errorf("%w: idempotency key was used for another patient", ErrConflict)
	}
	if src.ProcessingStatus != StatusCompleted {
		return nil, fmt.Errorf("%w: a write with this idempotency key is in progress or failed; retry later or use a new key", ErrConflict)
	}
	facts, _, err := s.facts.QueryFacts(ctx, clinical.FactQuery{TenantID: tenantID, PatientID: patientID, SourceID: src.ID,
		IncludeSuperseded: true, IncludeNegated: true, OrderBy: "source_index ASC", Limit: 500})
	if err != nil {
		return nil, err
	}
	result := &RecordResult{SourceID: src.ID, FactIDs: []string{}, ByLocalID: map[string]string{}, Replayed: true}
	for _, f := range facts {
		result.FactIDs = append(result.FactIDs, f.FactID)
		if f.LocalID != "" {
			result.ByLocalID[f.LocalID] = f.FactID
		}
	}
	summary, err := s.sources.LatestExtraction(ctx, tenantID, src.ID)
	if err != nil {
		return nil, err
	}
	if summary != nil {
		result.LinksStored = summary.LinksStored
	}
	return result, nil
}

// CorrectFact stores replacement as a new version of factID. The original is
// kept; its links follow to the new version. replacement must keep the fact type.
// Whatever the replacement omits keeps the original's value: raw_name, data,
// tags, confidence, assertion, subject, status, and the clinical time unless
// the replacement states a date. A reason is required.
func (s *WriteService) CorrectFact(ctx context.Context, tenantID, patientID string, actor Actor, factID string, replacement clinical.Fact, reason string) (*RecordResult, error) {
	if strings.TrimSpace(reason) == "" {
		return nil, &ValidationError{Problems: []string{"reason is required"}}
	}
	originals, err := s.facts.FactsByID(ctx, tenantID, patientID, []string{factID})
	if err != nil {
		return nil, err
	}
	if len(originals) == 0 {
		return nil, ErrNotFound
	}
	if replacement.FactType == "" {
		replacement.FactType = originals[0].FactType
	}
	if replacement.FactType != originals[0].FactType {
		return nil, &ValidationError{Problems: []string{"a correction must keep the fact_type; record a new fact instead"}}
	}
	superseded, err := s.facts.IsSuperseded(ctx, tenantID, factID)
	if err != nil {
		return nil, err
	}
	if superseded {
		return nil, fmt.Errorf("%w: fact already corrected; correct its latest version", ErrConflict)
	}
	replacement.ID, replacement.Links = "", nil
	orig := originals[0]
	if replacement.RawName == "" {
		replacement.RawName = orig.RawName
	}
	if replacement.Data == nil {
		replacement.Data = orig.Data
	}
	if replacement.Tags == nil {
		replacement.Tags = orig.Tags
	}
	if replacement.Confidence == 0 {
		replacement.Confidence = orig.Confidence
	}
	if replacement.Assertion == "" {
		replacement.Assertion = orig.Assertion
	}
	if replacement.Subject == "" {
		replacement.Subject = orig.Subject
	}
	if replacement.Status == "" && clinical.HasStatus(replacement.FactType) {
		replacement.Status = orig.Status
	}

	ex := &clinical.Extraction{SourceType: DocAgentEntry, Facts: []clinical.Fact{replacement}}
	outcome, verr := s.prepareStrict(ex, nil, actor)
	if verr != nil {
		return nil, verr
	}
	outcome.Facts[0].SupersedesFactID = factID
	if _, stated := replacement.StatedTime(); !stated {
		outcome.Facts[0].TS, outcome.Facts[0].TSSource = orig.TS, orig.TSSource
	}
	documentType := DocAgentEntry
	if actor.Origin == OriginAPI {
		documentType = DocAPIEntry
	}
	result, err := s.commit(ctx, tenantID, patientID, actor, documentType, "correction: "+reason, "", ex.Facts, outcome,
		func(tx db.Tx, sourceID string, factIDs []string) error {
			// A correction is also a review of the original; fact.corrected reports it
			if _, err := insertReview(ctx, tx, tenantID, patientID, factID, ReviewCorrected, factIDs[0], actor.ID); err != nil {
				return err
			}
			return emit(ctx, tx, tenantID, &events.FactCorrected{
				Envelope: s.envelope(events.TypeFactCorrected, tenantID), Change: change(patientID, actor),
				SourceID: sourceID, FactID: factIDs[0], SupersededFactID: factID,
			})
		})
	if err != nil && strings.Contains(err.Error(), "idx_patient_fact_supersedes") {
		return nil, fmt.Errorf("%w: fact was corrected concurrently", ErrConflict)
	}
	return result, err
}

// LinkFacts adds "source <linkType> target" between two existing facts. An
// inverse link type name is accepted and flipped. Re-linking returns the existing link.
func (s *WriteService) LinkFacts(ctx context.Context, tenantID, patientID string, actor Actor, sourceFactID, targetFactID, linkType, rationale string, confidence float64) (string, error) {
	if sourceFactID == targetFactID {
		return "", &ValidationError{Problems: []string{"a fact cannot link to itself"}, InvalidLink: true}
	}
	if confidence == 0 {
		confidence = 1
	}
	if confidence < 0 || confidence > 1 {
		return "", &ValidationError{Problems: []string{"confidence must be between 0 and 1"}}
	}
	found, err := s.facts.FactsByID(ctx, tenantID, patientID, []string{sourceFactID, targetFactID})
	if err != nil {
		return "", err
	}
	types := map[string]string{}
	for _, f := range found {
		types[f.FactID] = f.FactType
	}
	if types[sourceFactID] == "" || types[targetFactID] == "" {
		return "", ErrNotFound
	}

	name := strings.ToLower(strings.TrimSpace(linkType))
	lt, ok := s.ontology.LinkType(name)
	if !ok {
		for _, candidate := range s.ontology.LinkTypes {
			if candidate.Inverse == name {
				lt, ok = candidate, true
				sourceFactID, targetFactID = targetFactID, sourceFactID
				break
			}
		}
	}
	if !ok {
		return "", &ValidationError{Problems: []string{fmt.Sprintf("unknown link type %q", linkType)}, UnknownLinks: []string{linkType}, InvalidLink: true}
	}
	if !lt.Allows(types[sourceFactID], types[targetFactID]) {
		return "", &ValidationError{Problems: []string{fmt.Sprintf("%s does not connect %s to %s", lt.Type, types[sourceFactID], types[targetFactID])}, InvalidLink: true}
	}

	existing, err := s.facts.LinksFor(ctx, tenantID, patientID, []string{sourceFactID})
	if err != nil {
		return "", err
	}
	for _, l := range existing {
		if l.SourceFactID == sourceFactID && l.TargetFactID == targetFactID && l.Type == lt.Type {
			return l.LinkID, nil
		}
	}

	linkID := uuid.New().String()
	err = s.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		if err := s.facts.InsertLinks(ctx, tx, tenantID, patientID, []clinical.NewLink{{
			LinkID: linkID, SourceFactID: sourceFactID, TargetFactID: targetFactID, Type: lt.Type,
			Rationale: strings.TrimSpace(rationale), Confidence: confidence, Origin: actor.Origin,
			OntologyVersion: s.ontology.Version, RecordedBy: actor.ID,
		}}); err != nil {
			return err
		}
		return emit(ctx, tx, tenantID, &events.LinkChanged{
			Envelope: s.envelope(events.TypeLinkAdded, tenantID), Change: change(patientID, actor),
			LinkID: linkID, LinkType: lt.Type, SourceFactID: sourceFactID, TargetFactID: targetFactID,
		})
	})
	if err != nil {
		return "", err
	}
	return linkID, nil
}

// RetractLink records that a link no longer holds. The link row is kept.
func (s *WriteService) RetractLink(ctx context.Context, tenantID, patientID string, actor Actor, linkID, reason string) error {
	l, err := s.facts.GetLink(ctx, tenantID, patientID, linkID)
	if err != nil {
		return err
	}
	if l == nil {
		return ErrNotFound
	}
	if l.IsRetraction {
		return &ValidationError{Problems: []string{"link_id refers to a retraction, not a link"}}
	}
	if l.Retracted {
		return fmt.Errorf("%w: link already retracted", ErrConflict)
	}
	return s.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		if err := s.facts.InsertLinks(ctx, tx, tenantID, patientID, []clinical.NewLink{{
			SourceFactID: l.SourceFactID, TargetFactID: l.TargetFactID, Type: l.Type, Confidence: l.Confidence,
			Rationale: strings.TrimSpace(reason), Origin: actor.Origin, OntologyVersion: s.ontology.Version,
			RecordedBy: actor.ID, RetractsLinkID: l.LinkID,
		}}); err != nil {
			return err
		}
		return emit(ctx, tx, tenantID, &events.LinkChanged{
			Envelope: s.envelope(events.TypeLinkRetracted, tenantID), Change: change(patientID, actor),
			LinkID: l.LinkID, LinkType: l.Type, SourceFactID: l.SourceFactID, TargetFactID: l.TargetFactID,
		})
	})
}

// keyedEvent is an event with its bus key
type keyedEvent interface{ Key() []byte }

// emit records an event in the transaction of the change it describes; the
// dispatcher publishes it
func emit(ctx context.Context, tx db.Tx, tenantID string, event keyedEvent) error {
	payload, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	return outbox.Insert(ctx, tx, tenantID, event.Key(), payload)
}

func (s *WriteService) envelope(eventType, tenantID string) events.Envelope {
	return events.Envelope{Type: eventType, EventID: uuid.New().String(), TenantID: tenantID, OccurredAt: s.now().UTC()}
}

func change(patientID string, actor Actor) events.Change {
	return events.Change{PatientID: patientID, Origin: actor.Origin, RecordedBy: actor.ID}
}

// existingRefs resolves link targets that are not request-local ids as the patient's fact IDs
func (s *WriteService) existingRefs(ctx context.Context, tenantID, patientID string, ex *clinical.Extraction) (map[string]clinical.ExistingRef, error) {
	local := map[string]bool{}
	for _, f := range ex.Facts {
		if f.ID != "" {
			local[f.ID] = true
		}
	}
	var targets []string
	for _, f := range ex.Facts {
		for _, l := range f.Links {
			if t := strings.TrimSpace(l.Target); t != "" && !local[t] {
				if _, err := uuid.Parse(t); err == nil {
					targets = append(targets, t)
				}
			}
		}
	}
	refs := map[string]clinical.ExistingRef{}
	if len(targets) == 0 {
		return refs, nil
	}
	found, err := s.facts.FactsByID(ctx, tenantID, patientID, targets)
	if err != nil {
		return nil, err
	}
	for _, f := range found {
		refs[f.FactID] = clinical.ExistingRef{FactID: f.FactID, FactType: f.FactType}
	}
	return refs, nil
}

// prepareStrict validates against the ontology and refuses anything Prepare would drop
func (s *WriteService) prepareStrict(ex *clinical.Extraction, refs map[string]clinical.ExistingRef, actor Actor) (clinical.Outcome, *ValidationError) {
	unknown := map[string]bool{}
	for i := range ex.Facts {
		_, rejected := s.ontology.Validate(&ex.Facts[i])
		for _, t := range rejected {
			unknown[t] = true
		}
	}
	if len(unknown) > 0 {
		verr := &ValidationError{Suggestions: map[string][]string{}}
		for t := range unknown {
			verr.UnknownTags = append(verr.UnknownTags, t)
			verr.Suggestions[t] = s.ontology.Suggest(t, 5)
		}
		sort.Strings(verr.UnknownTags)
		verr.Problems = []string{"unknown tags: " + strings.Join(verr.UnknownTags, ", ")}
		return clinical.Outcome{}, verr
	}

	outcome := clinical.Prepare(ex, s.ontology, clinical.PrepareOptions{
		ReceivedAt: s.now().UTC(), PipelineVersion: "write-" + actor.Origin, ExistingRefs: refs,
	})
	// Any problem (rejected fact or link, duplicate or colliding id) refuses the write
	if len(outcome.Problems) > 0 {
		return clinical.Outcome{}, &ValidationError{Problems: outcome.Problems, UnknownLinks: outcome.RejectedLinkTypes,
			InvalidLink: outcome.RejectedFacts == 0 && outcome.RejectedLinks > 0}
	}
	// Safety-critical rules: extraction stores such facts flagged for review; a
	// caller writing structured facts can supply the missing fields, so the write is refused
	var safety *ValidationError
	for _, f := range outcome.Facts {
		for _, reason := range f.ReviewReasons {
			if safety == nil {
				safety = &ValidationError{}
			}
			safety.Problems = append(safety.Problems, fmt.Sprintf("fact %d: safety rule failed: %s", f.SourceIndex, reason))
			safety.ReviewReasons = append(safety.ReviewReasons, reason)
		}
	}
	if safety != nil {
		return clinical.Outcome{}, safety
	}
	for i := range outcome.Facts {
		outcome.Facts[i].RecordedBy = actor.ID
	}
	return outcome, nil
}

func (s *WriteService) commit(ctx context.Context, tenantID, patientID string, actor Actor, documentType, label, idempotencyKey string, submitted []clinical.Fact, outcome clinical.Outcome,
	emit func(tx db.Tx, sourceID string, factIDs []string) error) (*RecordResult, error) {
	payload, err := json.Marshal(map[string]interface{}{"facts": submitted})
	if err != nil {
		return nil, fmt.Errorf("marshal submitted facts: %w", err)
	}
	sourceID := uuid.New().String()
	channelMessageID := sourceID
	if idempotencyKey != "" {
		channelMessageID = idempotencyPrefix + idempotencyKey
	}
	src := NewSource(sourceID, tenantID, sourceChannel(documentType), channelMessageID, "application/json", inlineStorage+"extraction_log", payload)
	src.PatientID = patientID
	src.DocumentType = documentType
	src.ProcessingStatus = StatusProcessing
	src.Sender = SenderOf(actor.ID)
	// The label is free text: it is stored in the (encrypted) extraction payload, not in metadata
	src.Metadata = map[string]interface{}{"recorded_by": actor.ID, "origin": actor.Origin}
	createdID, err := s.sources.CreateSource(ctx, src)
	if err != nil {
		return nil, err
	}
	if createdID != sourceID {
		// A concurrent request with the same idempotency key created the source first
		result, err := s.replay(ctx, tenantID, patientID, documentType, idempotencyKey)
		if err == nil && result == nil {
			err = fmt.Errorf("%w: idempotency key conflict", ErrConflict)
		}
		return result, err
	}

	now := s.now().UTC()
	log := ExtractionLog{
		TenantID: tenantID, SourceID: sourceID, PatientID: patientID, StartedAt: now, CompletedAt: now,
		Status: "completed", SourceType: documentType, ExtractionModel: actor.Origin, OntologyVersion: s.ontology.Version,
		FactsExtracted: len(submitted), FactsStored: len(outcome.Facts), LinksExtracted: outcome.LinksExtracted,
		LinksStored: len(outcome.Links), RawOutput: payload, Summary: label,
	}
	ids, err := s.writer.commit(ctx, log, outcome, actor.ID, actor.Origin, func(tx db.Tx, factIDs []string) error {
		return emit(tx, sourceID, factIDs)
	})
	if err != nil {
		log.ErrorMessage = "commit failed: " + err.Error()
		log.FactsStored, log.LinksStored = 0, 0
		if ferr := s.sources.RecordFailure(ctx, log); ferr != nil {
			err = fmt.Errorf("%w (and recording the failure: %v)", err, ferr)
		}
		return nil, err
	}

	result := &RecordResult{SourceID: sourceID, FactIDs: ids, ByLocalID: map[string]string{}, LinksStored: len(outcome.Links)}
	for i, f := range outcome.Facts {
		if f.LocalID != "" {
			result.ByLocalID[f.LocalID] = ids[i]
		}
	}
	return result, nil
}
