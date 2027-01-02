// Package client calls the NoEMR platform API with a tenant API key. Clients
// (an intake app, a messaging integration, a feed) use it instead of the
// platform's database: everything they write goes through the API's
// validation, encryption and idempotency.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrPatientLimit is returned when an individual record already holds its owner
var ErrPatientLimit = errors.New("client: this record holds one patient")

// APIError is an error response from the platform
type APIError struct {
	Status  int
	Code    string
	Message string
	// Details explain validation errors (problems, unknown_tags, suggestions, ...)
	Details map[string]interface{}
	// RetryAfter is how long to wait after a 429; 0 when not given
	RetryAfter time.Duration
}

func (e *APIError) Error() string {
	return fmt.Sprintf("noemr api: %d %s: %s", e.Status, e.Code, e.Message)
}

// IsClientError reports whether err is a 4xx response other than 429: the
// request will not succeed if repeated unchanged
func IsClientError(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status >= 400 && apiErr.Status < 500 &&
		apiErr.Status != http.StatusTooManyRequests
}

// IsRateLimited reports whether err is a 429 response, and how long to wait
// before trying again
func IsRateLimited(err error) (time.Duration, bool) {
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.Status == http.StatusTooManyRequests {
		return apiErr.RetryAfter, true
	}
	return 0, false
}

// Client calls the platform API
type Client struct {
	baseURL string
	http    *http.Client
}

// BaseURL is the API address the client calls
func (c *Client) BaseURL() string { return c.baseURL }

// New creates a client for the API at baseURL (e.g. http://localhost:8086).
// httpClient may be nil (a client with a 60 s timeout is used).
func New(baseURL string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 60 * time.Second}
	}
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), http: httpClient}
}

// Organization is the organization an API key belongs to
type Organization struct {
	TenantID string   `json:"tenant_id"`
	Name     string   `json:"name"`
	OrgType  string   `json:"org_type"`
	Status   string   `json:"status"`
	KeyID    string   `json:"key_id"`
	Scopes   []string `json:"scopes"`
}

// Organization returns the key's organization; it also checks that the key is valid
func (c *Client) Organization(ctx context.Context, apiKey string) (*Organization, error) {
	var org Organization
	if err := c.do(ctx, apiKey, http.MethodGet, "/v1/organization", nil, "", nil, &org); err != nil {
		return nil, err
	}
	return &org, nil
}

// Identifier is a patient identifier: kind phone (E.164), email, mrn or external
type Identifier struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

// Patient is the result of ResolvePatient
type Patient struct {
	PatientID string `json:"patient_id"`
	Created   bool   `json:"created"`
}

// ResolvePatient finds the patient with the first identifier, creating one
// if none exists, and adds the other identifiers
func (c *Client) ResolvePatient(ctx context.Context, apiKey string, identifiers ...Identifier) (*Patient, error) {
	body, err := json.Marshal(map[string]interface{}{"identifiers": identifiers})
	if err != nil {
		return nil, err
	}
	var p Patient
	err = c.do(ctx, apiKey, http.MethodPost, "/v1/patients", bytes.NewReader(body), "application/json", nil, &p)
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.Code == "PATIENT_LIMIT" {
		return nil, ErrPatientLimit
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// Upload is a document to extract
type Upload struct {
	Data     []byte
	MimeType string
	// DocumentType is an optional hint: prescription_image, lab_pdf,
	// clinical_note, voice_note, fhir_bundle, hl7v2
	DocumentType string
	// Note is optional text sent with the document (a caption)
	Note string
	// ClientRef is returned in the extraction.completed event (≤ 200 characters)
	ClientRef string
	// IdempotencyKey makes a repeated upload return the first one's source
	IdempotencyKey string
}

// Uploaded is the result of UploadDocument
type Uploaded struct {
	SourceID  string `json:"source_id"`
	Status    string `json:"status"`
	Duplicate bool   `json:"duplicate"`
}

// UploadDocument stores a document for a patient and queues it for extraction.
// The outcome arrives as an extraction.completed event (pkg/events) and can
// be read with GetDocument.
func (c *Client) UploadDocument(ctx context.Context, apiKey, patientID string, up Upload) (*Uploaded, error) {
	q := url.Values{}
	if up.DocumentType != "" {
		q.Set("document_type", up.DocumentType)
	}
	if up.Note != "" {
		q.Set("note", up.Note)
	}
	if up.ClientRef != "" {
		q.Set("client_ref", up.ClientRef)
	}
	path := "/v1/patients/" + url.PathEscape(patientID) + "/documents"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	headers := map[string]string{}
	if up.IdempotencyKey != "" {
		headers["Idempotency-Key"] = up.IdempotencyKey
	}
	var out Uploaded
	if err := c.do(ctx, apiKey, http.MethodPost, path, bytes.NewReader(up.Data), up.MimeType, headers, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Document is a source document's processing state
type Document struct {
	SourceID     string          `json:"source_id"`
	PatientID    string          `json:"patient_id"`
	DocumentType string          `json:"document_type"`
	Status       string          `json:"status"`
	MimeType     string          `json:"mime_type"`
	SizeBytes    int64           `json:"size_bytes"`
	ReceivedAt   time.Time       `json:"received_at"`
	ClientRef    string          `json:"client_ref,omitempty"`
	Extraction   json.RawMessage `json:"extraction,omitempty"`
	Facts        json.RawMessage `json:"facts,omitempty"`
	FactsTotal   int             `json:"facts_total,omitempty"`
	// Summary is plain text about what was read, for a person; set once the
	// document is completed or failed
	Summary string `json:"summary,omitempty"`
}

// GetDocument reads a document's status, extraction counts, facts and plain-text summary
func (c *Client) GetDocument(ctx context.Context, apiKey, patientID, sourceID string) (*Document, error) {
	var d Document
	if err := c.do(ctx, apiKey, http.MethodGet, patientPath(patientID, "documents/"+url.PathEscape(sourceID)), nil, "", nil, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

func (c *Client) do(ctx context.Context, apiKey, method, path string, body io.Reader, contentType string, headers map[string]string, out interface{}) error {
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return fmt.Errorf("noemr api request: %w", err)
	}
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("noemr api %s %s: %w", method, routeOf(path), err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return fmt.Errorf("noemr api read response: %w", err)
	}
	if resp.StatusCode >= 300 {
		var e struct {
			Error struct {
				Code    string                 `json:"code"`
				Message string                 `json:"message"`
				Details map[string]interface{} `json:"details"`
			} `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		apiErr := &APIError{Status: resp.StatusCode, Code: e.Error.Code, Message: e.Error.Message, Details: e.Error.Details}
		if seconds, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && seconds > 0 {
			apiErr.RetryAfter = time.Duration(seconds) * time.Second
		}
		return apiErr
	}
	if raw, ok := out.(*[]byte); ok {
		*raw = data
		return nil
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("noemr api decode response: %w", err)
		}
	}
	return nil
}

// routeOf drops IDs and query strings from a path for error messages
func routeOf(path string) string {
	if i := strings.IndexByte(path, '?'); i >= 0 {
		path = path[:i]
	}
	parts := strings.Split(path, "/")
	if len(parts) > 3 {
		parts = parts[:3]
	}
	return strings.Join(parts, "/")
}
