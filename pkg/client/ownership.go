package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// NewRecord starts a personal record for the signed-in person
type NewRecord struct {
	// Role is owner (my own record) or custodian (for someone else)
	Role           string `json:"role"`
	DateOfBirth    string `json:"date_of_birth,omitempty"`
	Sex            string `json:"sex,omitempty"`
	LegalAuthority string `json:"legal_authority,omitempty"`
}

// RecordAccess is the caller's access to a record
type RecordAccess struct {
	PatientID string     `json:"patient_id"`
	GrantID   string     `json:"grant_id"`
	Role      string     `json:"role"`
	Scope     string     `json:"scope"`
	CanWrite  bool       `json:"can_write,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	Claimed   bool       `json:"claimed"`
}

// Grant is access a record's owner or custodian gave
type Grant struct {
	GrantID        string     `json:"grant_id"`
	PatientID      string     `json:"patient_id"`
	PrincipalID    string     `json:"principal_id"`
	Role           string     `json:"role"`
	Scope          string     `json:"scope"`
	CanWrite       bool       `json:"can_write"`
	LegalAuthority string     `json:"legal_authority,omitempty"`
	StartsAt       time.Time  `json:"starts_at"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
	GrantedBy      string     `json:"granted_by"`
	CreatedAt      time.Time  `json:"created_at"`
	RevokedAt      *time.Time `json:"revoked_at,omitempty"`
	RevokedBy      string     `json:"revoked_by,omitempty"`
}

// NewGrant gives a principal access to a record. Apps need ExpiresAt.
type NewGrant struct {
	PrincipalID string     `json:"principal_id"`
	Role        string     `json:"role"` // caregiver, viewer or app
	Scope       string     `json:"scope,omitempty"`
	CanWrite    bool       `json:"can_write,omitempty"`
	StartsAt    *time.Time `json:"starts_at,omitempty"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
}

// AccessLogEntry is one read or change of the record
type AccessLogEntry struct {
	Actor      string    `json:"actor"`
	GrantID    string    `json:"grant_id,omitempty"`
	Action     string    `json:"action"`
	Resource   string    `json:"resource"`
	TargetID   string    `json:"target_id,omitempty"`
	ViewerName string    `json:"viewer_name,omitempty"`
	At         time.Time `json:"at"`
}

// AccessLogPage is the result of AccessLog
type AccessLogPage struct {
	Entries    []AccessLogEntry `json:"entries"`
	TotalCount int              `json:"total_count"`
	HasMore    bool             `json:"has_more"`
}

// Me returns the signed-in person's principal ID
func (c *Client) Me(ctx context.Context, token string) (string, error) {
	var out struct {
		PrincipalID string `json:"principal_id"`
	}
	if err := c.do(ctx, token, http.MethodGet, "/v1/me", nil, "", nil, &out); err != nil {
		return "", err
	}
	return out.PrincipalID, nil
}

// StartRecord starts a personal record with the signed-in person as its owner or custodian
func (c *Client) StartRecord(ctx context.Context, token string, r NewRecord) (*RecordAccess, error) {
	var out RecordAccess
	if err := c.post(ctx, token, "/v1/patients", r, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListGrants lists a record's grants, revoked ones included (owner or custodian)
func (c *Client) ListGrants(ctx context.Context, token, patientID string) ([]Grant, error) {
	var out struct {
		Grants []Grant `json:"grants"`
	}
	if err := c.do(ctx, token, http.MethodGet, "/v1/patients/"+url.PathEscape(patientID)+"/grants", nil, "", nil, &out); err != nil {
		return nil, err
	}
	return out.Grants, nil
}

// CreateGrant gives a principal access to a record (owner or custodian)
func (c *Client) CreateGrant(ctx context.Context, token, patientID string, g NewGrant) (*Grant, error) {
	var out Grant
	if err := c.post(ctx, token, "/v1/patients/"+url.PathEscape(patientID)+"/grants", g, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RevokeGrant ends a grant at once (owner or custodian)
func (c *Client) RevokeGrant(ctx context.Context, token, patientID, grantID string) (*Grant, error) {
	var out Grant
	path := "/v1/patients/" + url.PathEscape(patientID) + "/grants/" + url.PathEscape(grantID) + "/revocation"
	if err := c.do(ctx, token, http.MethodPost, path, nil, "", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// AccessLog lists who read or changed the record, newest first (owner or custodian)
func (c *Client) AccessLog(ctx context.Context, token, patientID string, limit, offset int) (*AccessLogPage, error) {
	var out AccessLogPage
	path := fmt.Sprintf("/v1/patients/%s/access-log?limit=%d&offset=%d", url.PathEscape(patientID), limit, offset)
	if err := c.do(ctx, token, http.MethodGet, path, nil, "", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
