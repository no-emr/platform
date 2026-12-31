package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// PatientInfo is a record as listed: no identifiers
type PatientInfo struct {
	PatientID   string    `json:"patient_id"`
	DateOfBirth string    `json:"date_of_birth,omitempty"`
	Sex         string    `json:"sex,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// PatientList is one page of records
type PatientList struct {
	// Patients are a key's patients
	Patients []PatientInfo `json:"patients"`
	// Records are a signed-in person's records, with their access to each
	Records    []RecordAccess `json:"records"`
	TotalCount int            `json:"total_count"`
	HasMore    bool           `json:"has_more"`
}

// ListPatients lists the records the key can open, newest first (limit 0 means 50)
func (c *Client) ListPatients(ctx context.Context, apiKey string, limit, offset int) (*PatientList, error) {
	p := params{}
	p.number("limit", limit)
	p.number("offset", offset)
	return get[PatientList](ctx, c, apiKey, "/v1/patients", p)
}

// DocumentInfo is a document as listed
type DocumentInfo struct {
	SourceID     string    `json:"source_id"`
	DocumentType string    `json:"document_type"`
	Status       string    `json:"status"`
	MimeType     string    `json:"mime_type"`
	SizeBytes    int64     `json:"size_bytes"`
	ReceivedAt   time.Time `json:"received_at"`
	HasOriginal  bool      `json:"has_original"`
	ClientRef    string    `json:"client_ref,omitempty"`
}

// DocumentList is one page of a record's documents
type DocumentList struct {
	Documents  []DocumentInfo `json:"documents"`
	TotalCount int            `json:"total_count"`
	HasMore    bool           `json:"has_more"`
}

// ListDocuments lists a record's documents, newest first (limit 0 means 50)
func (c *Client) ListDocuments(ctx context.Context, apiKey, patientID string, limit, offset int) (*DocumentList, error) {
	p := params{}
	p.number("limit", limit)
	p.number("offset", offset)
	return get[DocumentList](ctx, c, apiKey, patientPath(patientID, "documents"), p)
}

// DownloadDocument returns the original file exactly as it was uploaded
func (c *Client) DownloadDocument(ctx context.Context, apiKey, patientID, sourceID string) ([]byte, error) {
	var data []byte
	err := c.do(ctx, apiKey, http.MethodGet, patientPath(patientID, "documents/"+url.PathEscape(sourceID)+"/content"), nil, "", nil, &data)
	return data, err
}

// Correction corrects a fact; empty fields keep the original's values
type Correction struct {
	Reason     string                 `json:"reason"`
	RawName    string                 `json:"raw_name,omitempty"`
	Assertion  string                 `json:"assertion,omitempty"`
	Subject    string                 `json:"subject,omitempty"`
	Status     string                 `json:"status,omitempty"`
	Data       map[string]interface{} `json:"data,omitempty"`
	Tags       []string               `json:"tags,omitempty"`
	Confidence float64                `json:"confidence,omitempty"`
}

// Corrected is the result of a correction
type Corrected struct {
	FactID           string `json:"fact_id"`
	SupersededFactID string `json:"superseded_fact_id"`
	SourceID         string `json:"source_id"`
}

// CorrectFact stores a new version of a fact; the original stays in the history
func (c *Client) CorrectFact(ctx context.Context, apiKey, patientID, factID string, corr Correction) (*Corrected, error) {
	var out Corrected
	err := c.post(ctx, apiKey, patientPath(patientID, "facts/"+url.PathEscape(factID)+"/corrections"), corr, &out)
	return &out, err
}

// LinkRequest links two facts of a record
type LinkRequest struct {
	SourceFactID string  `json:"source_fact_id"`
	TargetFactID string  `json:"target_fact_id"`
	LinkType     string  `json:"link_type"`
	Rationale    string  `json:"rationale,omitempty"`
	Confidence   float64 `json:"confidence,omitempty"`
}

// LinkFacts adds a link and returns its ID; adding an existing link returns that one
func (c *Client) LinkFacts(ctx context.Context, apiKey, patientID string, l LinkRequest) (string, error) {
	var out struct {
		LinkID string `json:"link_id"`
	}
	err := c.post(ctx, apiKey, patientPath(patientID, "links"), l, &out)
	return out.LinkID, err
}

// RetractLink records that a link does not hold
func (c *Client) RetractLink(ctx context.Context, apiKey, patientID, linkID, reason string) error {
	return c.post(ctx, apiKey, patientPath(patientID, "links/"+url.PathEscape(linkID)+"/retraction"),
		map[string]string{"reason": reason}, nil)
}

// Tag is a tag of the ontology
type Tag struct {
	TagID       string   `json:"tag_id"`
	Axis        string   `json:"axis"`
	Category    string   `json:"category,omitempty"`
	DisplayName string   `json:"display_name"`
	Definition  string   `json:"definition,omitempty"`
	ParentTags  []string `json:"parent_tags,omitempty"`
}

// TagQuery filters ListTags
type TagQuery struct {
	Axis, Search, ParentTag string
	Limit, Offset           int
}

// TagPage is one page of tags
type TagPage struct {
	Tags            []Tag  `json:"tags"`
	TotalCount      int    `json:"total_count"`
	HasMore         bool   `json:"has_more"`
	OntologyVersion string `json:"ontology_version"`
}

// ListTags searches the tag ontology
func (c *Client) ListTags(ctx context.Context, apiKey string, q TagQuery) (*TagPage, error) {
	p := params{}
	p.text("axis", q.Axis)
	p.text("search", q.Search)
	p.text("parent_tag", q.ParentTag)
	p.number("limit", q.Limit)
	p.number("offset", q.Offset)
	return get[TagPage](ctx, c, apiKey, "/v1/tags", p)
}

func (c *Client) post(ctx context.Context, apiKey, path string, body, out interface{}) error {
	data, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("noemr api encode request: %w", err)
	}
	return c.do(ctx, apiKey, http.MethodPost, path, bytes.NewReader(data), "application/json", nil, out)
}
