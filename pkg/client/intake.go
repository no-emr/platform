package client

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"time"
)

// HeldDocument is a document in the record's inbox
type HeldDocument struct {
	SourceID   string    `json:"source_id"`
	Reason     string    `json:"reason"` // unknown_sender or wrong_person
	Sender     string    `json:"sender,omitempty"`
	MimeType   string    `json:"mime_type"`
	SizeBytes  int64     `json:"size_bytes"`
	ReceivedAt time.Time `json:"received_at"`
	HeldAt     time.Time `json:"held_at"`
}

// SetName stores the record's name for the wrong-person check (signed-in owner or custodian)
func (c *Client) SetName(ctx context.Context, token, patientID, name string) error {
	body, err := json.Marshal(map[string]string{"name": name})
	if err != nil {
		return err
	}
	return c.do(ctx, token, http.MethodPut, patientPath(patientID, "name"), bytes.NewReader(body), "application/json", nil, nil)
}

// Inbox lists the record's held documents
func (c *Client) Inbox(ctx context.Context, token, patientID string) ([]HeldDocument, error) {
	var out struct {
		Items []HeldDocument `json:"items"`
	}
	if err := c.do(ctx, token, http.MethodGet, patientPath(patientID, "inbox"), nil, "", nil, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

// AcceptHeld queues a held document for extraction; to decline, use RemoveDocument
func (c *Client) AcceptHeld(ctx context.Context, token, patientID, sourceID string) error {
	return c.post(ctx, token, patientPath(patientID, "inbox/"+url.PathEscape(sourceID)+"/acceptance"), nil, nil)
}

// FactReview is a person's decision about a fact
type FactReview struct {
	ReviewID        string    `json:"review_id"`
	FactID          string    `json:"fact_id"`
	Decision        string    `json:"decision"`
	CorrectedFactID string    `json:"corrected_fact_id,omitempty"`
	ReviewedBy      string    `json:"reviewed_by"`
	ReviewedAt      time.Time `json:"reviewed_at"`
}

// ReviewFact confirms or rejects a fact (a signed-in person with write)
func (c *Client) ReviewFact(ctx context.Context, token, patientID, factID, decision string) (*FactReview, error) {
	var out FactReview
	if err := c.post(ctx, token, patientPath(patientID, "facts/"+url.PathEscape(factID)+"/reviews"), map[string]string{"decision": decision}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
