package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/no-emr/platform/internal/access"
	"github.com/no-emr/platform/internal/erase"
	"github.com/no-emr/platform/internal/export"
)

// Exports builds and returns archives of a whole record (internal/export)
type Exports interface {
	Create(ctx context.Context, tenantID, patientID, requestedBy, passphrase string) (*export.Export, error)
	Download(ctx context.Context, tenantID, patientID, exportID string) (*export.Export, []byte, error)
}

type exportRequest struct {
	// Passphrase, when given, encrypts the archive; it is not stored
	Passphrase string `json:"passphrase"`
}

// createExport writes the whole record to an archive the owner can download
// until it expires
func (s *Server) createExport(c *gin.Context) {
	if s.deps.Exports == nil {
		abort(c, http.StatusServiceUnavailable, "EXPORT_UNAVAILABLE", "exports are not configured on this host", nil)
		return
	}
	var req exportRequest
	if c.Request.ContentLength != 0 && !bindStrict(c, &req) {
		return
	}
	d := decision(c)
	e, err := s.deps.Exports.Create(c.Request.Context(), d.TenantID, d.PatientID, caller(c).ActorID, req.Passphrase)
	if err != nil {
		exportError(c, err)
		return
	}
	c.JSON(http.StatusCreated, e)
}

// getExport downloads a stored archive
func (s *Server) getExport(c *gin.Context) {
	if !noQuery(c) {
		return
	}
	if s.deps.Exports == nil {
		abort(c, http.StatusServiceUnavailable, "EXPORT_UNAVAILABLE", "exports are not configured on this host", nil)
		return
	}
	d := decision(c)
	e, data, err := s.deps.Exports.Download(c.Request.Context(), d.TenantID, d.PatientID, c.Param("export_id"))
	if err != nil {
		exportError(c, err)
		return
	}
	mime := "application/zip"
	if e.Encrypted {
		mime = "application/octet-stream"
	}
	c.Header("Content-Disposition", `attachment; filename="`+e.FileName()+`"`)
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, mime, data)
}

// Imports restores an archive as a new record owned by the caller
type Imports interface {
	Import(ctx context.Context, caller access.Caller, archive []byte, passphrase string) (*export.Imported, error)
}

// importRecord restores an export on this host. The caller becomes its owner;
// the old grants arrive as history and give nobody access.
func (s *Server) importRecord(c *gin.Context) {
	if s.deps.Imports == nil {
		abort(c, http.StatusServiceUnavailable, "IMPORT_UNAVAILABLE", "imports are not configured on this host", nil)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, s.deps.MaxImportBytes+1<<20)
	file, err := c.FormFile("archive")
	if err != nil {
		abort(c, http.StatusBadRequest, "INVALID_REQUEST", "send the archive as multipart field \"archive\" (at most the host's import limit)", nil)
		return
	}
	if file.Size > s.deps.MaxImportBytes {
		abort(c, http.StatusRequestEntityTooLarge, "TOO_LARGE", "the archive is larger than this host accepts", nil)
		return
	}
	f, err := file.Open()
	if err != nil {
		internalError(c, err)
		return
	}
	archive, err := io.ReadAll(f)
	f.Close()
	if err != nil {
		internalError(c, err)
		return
	}
	out, err := s.deps.Imports.Import(c.Request.Context(), caller(c), archive, c.PostForm("passphrase"))
	if err != nil {
		var verr *export.ValidationError
		switch {
		case errors.Is(err, export.ErrCollision):
			abort(c, http.StatusConflict, "IMPORT_COLLISION", err.Error(), nil)
		case errors.As(err, &verr):
			abort(c, http.StatusUnprocessableEntity, "INVALID_ARCHIVE", verr.Message, nil)
		default:
			accessError(c, err)
		}
		return
	}
	c.JSON(http.StatusCreated, out)
}

func exportError(c *gin.Context, err error) {
	var verr *export.ValidationError
	switch {
	case errors.Is(err, export.ErrNotFound):
		abort(c, http.StatusNotFound, "EXPORT_NOT_FOUND", "export not found or expired", nil)
	case errors.Is(err, export.ErrNotPersonal):
		abort(c, http.StatusConflict, "NOT_PERSONAL_RECORD", err.Error(), nil)
	case errors.As(err, &verr):
		abort(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", verr.Message, nil)
	default:
		internalError(c, err)
	}
}

// Eraser deletes records and removes documents (internal/erase)
type Eraser interface {
	Request(ctx context.Context, d *access.Decision, confirm string) (*erase.Deletion, error)
	Cancel(ctx context.Context, d *access.Decision) error
	RemoveDocument(ctx context.Context, d *access.Decision, sourceID string) (*erase.Removal, error)
}

type deletionRequest struct {
	// ConfirmPatientID repeats the record's ID, so a stray request cannot delete it
	ConfirmPatientID string `json:"confirm_patient_id"`
}

// requestDeletion locks the record now and erases it when the window ends
func (s *Server) requestDeletion(c *gin.Context) {
	if s.deps.Erase == nil {
		abort(c, http.StatusServiceUnavailable, "DELETION_UNAVAILABLE", "deletion is not configured on this host", nil)
		return
	}
	var req deletionRequest
	if !bindStrict(c, &req) {
		return
	}
	out, err := s.deps.Erase.Request(c.Request.Context(), decision(c), req.ConfirmPatientID)
	if err != nil {
		eraseError(c, err)
		return
	}
	c.JSON(http.StatusAccepted, out)
}

// cancelDeletion unlocks the record during the window
func (s *Server) cancelDeletion(c *gin.Context) {
	if s.deps.Erase == nil {
		abort(c, http.StatusServiceUnavailable, "DELETION_UNAVAILABLE", "deletion is not configured on this host", nil)
		return
	}
	if err := s.deps.Erase.Cancel(c.Request.Context(), decision(c)); err != nil {
		eraseError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// removeDocument erases one document and what came from it
func (s *Server) removeDocument(c *gin.Context) {
	if s.deps.Erase == nil {
		abort(c, http.StatusServiceUnavailable, "DELETION_UNAVAILABLE", "deletion is not configured on this host", nil)
		return
	}
	out, err := s.deps.Erase.RemoveDocument(c.Request.Context(), decision(c), c.Param("source_id"))
	if err != nil {
		eraseError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func eraseError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, erase.ErrNotFound):
		abort(c, http.StatusNotFound, "NOT_FOUND", "not found", nil)
	case errors.Is(err, erase.ErrSignInAgain):
		abort(c, http.StatusUnauthorized, "SIGN_IN_AGAIN", err.Error(), nil)
	case errors.Is(err, erase.ErrConfirm):
		abort(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", err.Error(), nil)
	case errors.Is(err, erase.ErrNotPersonal):
		abort(c, http.StatusConflict, "NOT_PERSONAL_RECORD", err.Error(), nil)
	case errors.Is(err, erase.ErrPending):
		abort(c, http.StatusConflict, "CONFLICT", err.Error(), nil)
	default:
		internalError(c, err)
	}
}

// getFHIR returns the record's current facts as a FHIR R4 collection Bundle:
// a view for other systems, not the archive. Facts FHIR cannot hold here are
// left out and counted in NoEMR-Facts-Not-Carried.
func (s *Server) getFHIR(c *gin.Context) {
	if !noQuery(c) {
		return
	}
	d := decision(c)
	out, err := export.BuildFHIR(c.Request.Context(), s.deps.Facts, d.TenantID, d.PatientID, time.Now())
	if err != nil {
		internalError(c, err)
		return
	}
	body, err := json.Marshal(out.Bundle)
	if err != nil {
		internalError(c, err)
		return
	}
	left := 0
	for _, n := range out.NotCarried {
		left += n
	}
	c.Header("NoEMR-Facts-Not-Carried", strconv.Itoa(left))
	c.Data(http.StatusOK, "application/fhir+json", body)
}
