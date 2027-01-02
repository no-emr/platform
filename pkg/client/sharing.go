package client

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// SummaryItem is one fact in a visit summary section
type SummaryItem struct {
	FactID       string            `json:"fact_id"`
	SourceID     string            `json:"source_id"`
	RawName      string            `json:"raw_name"`
	Date         string            `json:"date,omitempty"`
	Status       string            `json:"status,omitempty"`
	Value        *float64          `json:"value,omitempty"`
	Unit         string            `json:"unit,omitempty"`
	NeedsReview  bool              `json:"needs_review,omitempty"`
	Details      map[string]string `json:"details,omitempty"`
	AlsoRecorded []SummaryItem     `json:"also_recorded,omitempty"`
}

// SummarySection is one section: recorded, none_known, not_recorded or needs_review
type SummarySection struct {
	Key    string        `json:"key"`
	Title  string        `json:"title"`
	State  string        `json:"state"`
	Items  []SummaryItem `json:"items"`
	Absent []SummaryItem `json:"absent,omitempty"`
	More   int           `json:"more,omitempty"`
}

// VisitSummary is the one-page summary built by code from current facts
type VisitSummary struct {
	PatientID   string           `json:"patient_id"`
	Template    string           `json:"template"`
	GeneratedAt time.Time        `json:"generated_at"`
	LeftOut     int              `json:"left_out,omitempty"`
	Sections    []SummarySection `json:"sections"`
}

// VisitSummary reads the record's visit summary
func (c *Client) VisitSummary(ctx context.Context, token, patientID string) (*VisitSummary, error) {
	var out VisitSummary
	if err := c.do(ctx, token, http.MethodGet, patientPath(patientID, "visit-summary"), nil, "", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Share is a share link as its owner sees it
type Share struct {
	ShareID         string     `json:"share_id"`
	GrantID         string     `json:"grant_id"`
	CreatedAt       time.Time  `json:"created_at"`
	ExpiresAt       time.Time  `json:"expires_at"`
	Passcode        bool       `json:"passcode"`
	LeftOut         int        `json:"left_out"`
	Documents       int        `json:"documents"`
	FailedPasscodes int        `json:"failed_passcodes"`
	EndedAt         *time.Time `json:"ended_at,omitempty"`
	State           string     `json:"state"`
}

// CreatedShare is a new share; Key is shown once and belongs in the link's fragment
type CreatedShare struct {
	Share
	Key      string `json:"key"`
	OpenPath string `json:"open_path"`
	// ViewPath is the viewer page; Link gives the whole link
	ViewPath string `json:"view_path"`
}

// Link is the link to send: the viewer page with the key in its fragment,
// which browsers do not send to the server
func (s *CreatedShare) Link(baseURL string) string {
	return strings.TrimRight(baseURL, "/") + s.ViewPath + "#" + s.Key
}

// NewShare is what the owner chose to share
type NewShare struct {
	ExpiresAt time.Time `json:"expires_at"`
	Passcode  string    `json:"passcode,omitempty"`
	LeaveOut  []string  `json:"leave_out,omitempty"`
}

// CreateShare freezes the visit summary into a share link (signed-in owner or custodian)
func (c *Client) CreateShare(ctx context.Context, token, patientID string, req NewShare) (*CreatedShare, error) {
	var out CreatedShare
	if err := c.post(ctx, token, patientPath(patientID, "shares"), req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListShares returns the record's shares, newest first
func (c *Client) ListShares(ctx context.Context, token, patientID string) ([]Share, error) {
	var out struct {
		Shares []Share `json:"shares"`
	}
	if err := c.do(ctx, token, http.MethodGet, patientPath(patientID, "shares"), nil, "", nil, &out); err != nil {
		return nil, err
	}
	return out.Shares, nil
}

// EndShare ends a share and deletes its copy
func (c *Client) EndShare(ctx context.Context, token, patientID, shareID string) (*Share, error) {
	var out Share
	if err := c.post(ctx, token, patientPath(patientID, "shares/"+url.PathEscape(shareID)+"/revocation"), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// OpenShare fetches a share's encrypted copy, as docs/api/SHARES.md describes
// it; it needs no key or sign-in
func (c *Client) OpenShare(ctx context.Context, shareID, passcode, viewerName string) ([]byte, error) {
	body, err := json.Marshal(map[string]string{"passcode": passcode, "viewer_name": viewerName})
	if err != nil {
		return nil, err
	}
	var data []byte
	err = c.do(ctx, "", http.MethodPost, "/v1/shares/"+url.PathEscape(shareID)+"/open", bytes.NewReader(body), "application/json", nil, &data)
	return data, err
}
