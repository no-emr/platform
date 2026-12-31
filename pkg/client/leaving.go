package client

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/url"
	"time"
)

// Export is a stored archive of a whole record
type Export struct {
	ExportID  string    `json:"export_id"`
	PatientID string    `json:"patient_id"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
	SizeBytes int64     `json:"size_bytes"`
	SHA256    string    `json:"sha256"`
	Encrypted bool      `json:"encrypted"`
}

// CreateExport writes the record to one archive (signed-in owner or custodian;
// token is their sign-in token). A passphrase, when given, encrypts it.
func (c *Client) CreateExport(ctx context.Context, token, patientID, passphrase string) (*Export, error) {
	var out Export
	body := map[string]string{}
	if passphrase != "" {
		body["passphrase"] = passphrase
	}
	if err := c.post(ctx, token, patientPath(patientID, "exports"), body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DownloadExport returns a stored archive, as docs/data-model/EXPORT.md describes it
func (c *Client) DownloadExport(ctx context.Context, token, patientID, exportID string) ([]byte, error) {
	var data []byte
	err := c.do(ctx, token, http.MethodGet, patientPath(patientID, "exports/"+url.PathEscape(exportID)), nil, "", nil, &data)
	return data, err
}

// Imported is a record restored from an export
type Imported struct {
	PatientID string `json:"patient_id"`
	GrantID   string `json:"grant_id"`
	Role      string `json:"role"`
	Facts     int    `json:"facts"`
	Documents int    `json:"documents"`
}

// ImportRecord restores an export as a new record owned by the signed-in
// caller; passphrase is needed only for a locked archive
func (c *Client) ImportRecord(ctx context.Context, token string, archive []byte, passphrase string) (*Imported, error) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("archive", "noemr-export.zip")
	if err != nil {
		return nil, err
	}
	if _, err := fw.Write(archive); err != nil {
		return nil, err
	}
	if passphrase != "" {
		if err := mw.WriteField("passphrase", passphrase); err != nil {
			return nil, err
		}
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}
	var out Imported
	if err := c.do(ctx, token, http.MethodPost, "/v1/imports", &buf, mw.FormDataContentType(), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Deletion is a requested deletion of a record
type Deletion struct {
	PatientID   string    `json:"patient_id"`
	RequestedAt time.Time `json:"requested_at"`
	EraseAfter  time.Time `json:"erase_after"`
}

// RequestDeletion locks the record now and has it erased after the host's
// cancellation window. The token must come from a sign-in within 10 minutes.
func (c *Client) RequestDeletion(ctx context.Context, token, patientID string) (*Deletion, error) {
	var out Deletion
	if err := c.post(ctx, token, patientPath(patientID, "deletion"), map[string]string{"confirm_patient_id": patientID}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CancelDeletion opens the record again during the window
func (c *Client) CancelDeletion(ctx context.Context, token, patientID string) error {
	return c.do(ctx, token, http.MethodDelete, patientPath(patientID, "deletion"), nil, "", nil, nil)
}

// Removal is what removing a document left: its ID and times
type Removal struct {
	SourceID     string    `json:"source_id"`
	FactsRemoved int       `json:"facts_removed"`
	RemovedAt    time.Time `json:"removed_at"`
}

// RemoveDocument erases one document, the facts from it and their links
func (c *Client) RemoveDocument(ctx context.Context, token, patientID, sourceID string) (*Removal, error) {
	var out Removal
	if err := c.do(ctx, token, http.MethodDelete, patientPath(patientID, "documents/"+url.PathEscape(sourceID)), nil, "", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// FHIR returns the record's current facts as a FHIR R4 collection Bundle
// (JSON): a view for other systems, not the archive. Facts FHIR cannot hold
// there are left out.
func (c *Client) FHIR(ctx context.Context, token, patientID string) ([]byte, error) {
	var data []byte
	err := c.do(ctx, token, http.MethodGet, patientPath(patientID, "fhir"), nil, "", nil, &data)
	return data, err
}
