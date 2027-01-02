// Package events defines what the platform publishes about its work on the
// events topic (bus.TopicEvents). Events carry IDs, counts and statuses only:
// no clinical content and no identifiers of a person.
//
// Any client may consume the topic: an intake app can fetch the document's
// plain-text summary (GET /v1/patients/{id}/documents/{source_id}) to reply to the sender, an
// integration can mirror new facts, a dashboard can count extractions. The same JSON is the body of webhook deliveries
// (VerifySignature authenticates them).
//
// Consumers must ignore event types they do not know and tolerate duplicates:
// an event can arrive twice with the same EventID, and extraction.completed is
// published again, with a new EventID and Replayed set, when the bus
// redelivers a job that was already done.
package events

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Event types
const (
	// TypeExtractionCompleted: the processor finished with a document, whether
	// facts were stored or extraction failed
	TypeExtractionCompleted = "extraction.completed"
	// TypeFactsRecorded: structured facts were written (API or MCP)
	TypeFactsRecorded = "facts.recorded"
	// TypeFactCorrected: a fact was superseded by a corrected version
	TypeFactCorrected = "fact.corrected"
	// TypeLinkAdded and TypeLinkRetracted: a link between two existing facts changed
	TypeLinkAdded     = "link.added"
	TypeLinkRetracted = "link.retracted"
	// TypeFactReviewed: a person confirmed or rejected a fact
	TypeFactReviewed = "fact.reviewed"

	// TypeDocumentRemoved: the owner removed a document, its file and the facts from it
	TypeDocumentRemoved = "document.removed"
	// TypeInboxAccepted: the owner accepted a held document; it is queued for extraction
	TypeInboxAccepted = "inbox.accepted"
	// TypeGrantCreated and TypeGrantRevoked: access to the record was given or ended
	TypeGrantCreated = "grant.created"
	TypeGrantRevoked = "grant.revoked"
	// TypeShareCreated, TypeShareOpened and TypeShareRevoked: a share link was
	// made, opened with the right passcode, or ended (by the owner, or because
	// a document it cites was removed)
	TypeShareCreated = "share.created"
	TypeShareOpened  = "share.opened"
	TypeShareRevoked = "share.revoked"
	// TypeDeletionRequested and TypeDeletionCancelled: the record was locked
	// for erasure, or unlocked within the window
	TypeDeletionRequested = "deletion.requested"
	TypeDeletionCancelled = "deletion.cancelled"
	// TypeRecordErased: the record and everything in it were erased. Its
	// webhooks go with it, so this event reaches the events topic only.
	TypeRecordErased = "record.erased"
)

// Types lists every event type
var Types = []string{TypeExtractionCompleted, TypeFactsRecorded, TypeFactCorrected, TypeLinkAdded, TypeLinkRetracted, TypeFactReviewed,
	TypeDocumentRemoved, TypeInboxAccepted, TypeGrantCreated, TypeGrantRevoked, TypeShareCreated, TypeShareOpened, TypeShareRevoked,
	TypeDeletionRequested, TypeDeletionCancelled, TypeRecordErased}

// NewEnvelope starts an event of eventType with a fresh ID
func NewEnvelope(eventType, tenantID string, at time.Time) Envelope {
	return Envelope{Type: eventType, EventID: uuid.NewString(), TenantID: tenantID, OccurredAt: at.UTC()}
}

// Extraction statuses
const (
	// StatusCompleted: every extracted fact was stored
	StatusCompleted = "completed"
	// StatusPartial: some facts, tags or links were rejected; the rest were stored
	StatusPartial = "partial"
	// StatusFailed: nothing was stored (unreadable document, model or storage failure)
	StatusFailed = "failed"
	// StatusHeld: the document went to the inbox (the name on it did not
	// match the record); nothing was stored until the owner accepts it
	StatusHeld = "held"
)

// Envelope is the common part of every event, used to dispatch by type
type Envelope struct {
	Type       string    `json:"type"`
	EventID    string    `json:"event_id"`
	TenantID   string    `json:"tenant_id"`
	OccurredAt time.Time `json:"occurred_at"`
}

// ExtractionCompleted reports the outcome of extracting one source document
type ExtractionCompleted struct {
	Envelope

	PatientID string `json:"patient_id"`
	SourceID  string `json:"source_id"`
	// ClientRef is the opaque reference the uploading client gave the document
	ClientRef string `json:"client_ref,omitempty"`
	// DocumentType is the source type the processor used (prescription_image, lab_pdf, ...)
	DocumentType string `json:"document_type"`
	Status       string `json:"status"`

	FactsExtracted int      `json:"facts_extracted"`
	FactsStored    int      `json:"facts_stored"`
	FactIDs        []string `json:"fact_ids,omitempty"`
	LinksStored    int      `json:"links_stored"`
	// NeedsReview counts stored facts that failed a safety-critical rule
	NeedsReview int `json:"facts_needs_review"`

	// Replayed is set when the job was delivered again after the document had
	// already been processed: nothing new was stored, and FactIDs is empty
	Replayed bool `json:"replayed,omitempty"`
}

// Key orders events on the bus: all events about one document go to one partition
func (e *ExtractionCompleted) Key() []byte { return []byte(e.SourceID) }

// ToJSON serializes the event
func (e *ExtractionCompleted) ToJSON() ([]byte, error) { return json.Marshal(e) }

// Change says who changed the record and how
type Change struct {
	PatientID string `json:"patient_id"`
	// Origin is api, agent or clinician
	Origin string `json:"origin"`
	// RecordedBy is the ID of the API key or token that wrote (key:<id>), so a
	// client can recognize its own writes
	RecordedBy string `json:"recorded_by"`
}

// Key orders events on the bus: all changes to one patient's record go to one partition
func (c Change) Key() []byte { return []byte(c.PatientID) }

// FactsRecorded reports structured facts written together. Facts extracted from
// documents are reported by ExtractionCompleted instead.
type FactsRecorded struct {
	Envelope
	Change

	SourceID    string   `json:"source_id"`
	FactIDs     []string `json:"fact_ids"`
	LinksStored int      `json:"links_stored"`
}

// FactCorrected reports a new version of a fact
type FactCorrected struct {
	Envelope
	Change

	SourceID string `json:"source_id"`
	// FactID is the new version; SupersededFactID the one it replaces
	FactID           string `json:"fact_id"`
	SupersededFactID string `json:"superseded_fact_id"`
}

// FactReviewed reports a person confirming or rejecting a fact; a rejected
// fact has left the current views. A correction is reported as fact.corrected.
type FactReviewed struct {
	Envelope
	Change

	FactID   string `json:"fact_id"`
	ReviewID string `json:"review_id"`
	// Decision is confirmed or rejected
	Decision string `json:"decision"`
}

// LinkChanged reports a link that was added or retracted (see Type)
type LinkChanged struct {
	Envelope
	Change

	LinkID       string `json:"link_id"`
	LinkType     string `json:"link_type"`
	SourceFactID string `json:"source_fact_id"`
	TargetFactID string `json:"target_fact_id"`
}

// Action says whose record changed and who changed it. By is the acting
// principal, key (key:<id>) or share link (share:<id>).
type Action struct {
	PatientID string `json:"patient_id"`
	By        string `json:"by"`
}

// Key orders events on the bus: all changes to one patient's record go to one partition
func (a Action) Key() []byte { return []byte(a.PatientID) }

// DocumentRemoved reports a removed document (document.removed)
type DocumentRemoved struct {
	Envelope
	Action

	SourceID     string `json:"source_id"`
	FactsRemoved int    `json:"facts_removed"`
}

// InboxAccepted reports a held document released for extraction (inbox.accepted).
// Its extraction.completed follows.
type InboxAccepted struct {
	Envelope
	Action

	SourceID string `json:"source_id"`
}

// GrantChanged reports a grant given or ended (grant.created, grant.revoked).
// Grants behind share links are reported as share events instead.
type GrantChanged struct {
	Envelope
	Action

	GrantID     string     `json:"grant_id"`
	PrincipalID string     `json:"principal_id"`
	Role        string     `json:"role"`
	Scope       string     `json:"scope"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
}

// Share end reasons
const (
	ShareEndedByOwner   = "ended"
	ShareEndedByRemoval = "document_removed"
)

// ShareChanged reports a share link made, opened or ended (share.created,
// share.opened, share.revoked). It never carries the key, the passcode or the
// name a viewer typed.
type ShareChanged struct {
	Envelope
	Action

	ShareID   string     `json:"share_id"`
	GrantID   string     `json:"grant_id,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	// Reason is why a share ended: ended, document_removed
	Reason string `json:"reason,omitempty"`
}

// DeletionChanged reports a deletion requested or cancelled
// (deletion.requested, deletion.cancelled)
type DeletionChanged struct {
	Envelope
	Action

	// EraseAfter is when the record will be erased unless cancelled
	EraseAfter *time.Time `json:"erase_after,omitempty"`
}

// RecordErased reports an erased record (record.erased). The tenant ID in
// the envelope names it; nothing else about it remains.
type RecordErased struct {
	Envelope
}

// Key orders events on the bus
func (e *RecordErased) Key() []byte { return []byte(e.TenantID) }

// Decode reads the envelope of any event. Use its Type to choose the struct to
// unmarshal into.
func Decode(data []byte) (*Envelope, error) {
	var env Envelope
	if err := json.Unmarshal(data, &env); err != nil {
		return nil, fmt.Errorf("decode event: %w", err)
	}
	if env.Type == "" {
		return nil, fmt.Errorf("decode event: missing type")
	}
	return &env, nil
}

// DecodeExtractionCompleted reads an extraction.completed event
func DecodeExtractionCompleted(data []byte) (*ExtractionCompleted, error) {
	var e ExtractionCompleted
	if err := json.Unmarshal(data, &e); err != nil {
		return nil, fmt.Errorf("decode extraction.completed: %w", err)
	}
	if e.Type != TypeExtractionCompleted {
		return nil, fmt.Errorf("decode extraction.completed: event type is %q", e.Type)
	}
	return &e, nil
}
