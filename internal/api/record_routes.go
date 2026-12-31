package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/no-emr/platform/internal/access"
	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/internal/mcp"
)

// page reads limit and offset strictly; limit defaults to 50 and is capped at 200
func page(q *queryParams) (int, int) {
	limit := q.integer("limit")
	if limit == 0 {
		limit = 50
	}
	if limit > 200 {
		q.fail("limit must be at most 200")
	}
	return limit, q.integer("offset")
}

// listPatients lists the records the caller can open: a person's grants, or
// the patients of a key's organization
func (s *Server) listPatients(c *gin.Context) {
	q := &queryParams{values: c.Request.URL.Query()}
	limit, offset := page(q)
	if err := q.check(); err != nil {
		abort(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error(), nil)
		return
	}
	who := caller(c)
	if who.IsPrincipal() {
		records, err := s.deps.Access.Records(c.Request.Context(), who)
		if err != nil {
			accessError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"records": records, "total_count": len(records), "has_more": false})
		return
	}
	if err := access.KeyMay(who, access.ActionRead); err != nil {
		accessError(c, err)
		return
	}
	patients, total, err := s.deps.Patients.List(c.Request.Context(), who.TenantID, limit, offset)
	if err != nil {
		internalError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"patients": patients, "total_count": total, "has_more": offset+len(patients) < total})
}

// listDocuments lists a patient's source documents, newest first
func (s *Server) listDocuments(c *gin.Context) {
	patientID := decision(c).PatientID
	q := &queryParams{values: c.Request.URL.Query()}
	limit, offset := page(q)
	if err := q.check(); err != nil {
		abort(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error(), nil)
		return
	}
	docs, total, err := s.deps.Sources.ListSources(c.Request.Context(), decision(c).TenantID, patientID, limit, offset)
	if err != nil {
		internalError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"documents": docs, "total_count": total, "has_more": offset+len(docs) < total})
}

// patientSource loads the named source document and checks it belongs to the named patient
func (s *Server) patientSource(c *gin.Context) (*ingest.Source, bool) {
	patientID, sourceID := decision(c).PatientID, c.Param("source_id")
	if err := (&queryParams{values: c.Request.URL.Query()}).check(); err != nil {
		abort(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error(), nil)
		return nil, false
	}
	if _, err := uuid.Parse(sourceID); err != nil {
		abort(c, http.StatusNotFound, "NOT_FOUND", "document not found", nil)
		return nil, false
	}
	src, err := s.deps.Sources.GetSource(c.Request.Context(), decision(c).TenantID, sourceID)
	if errors.Is(err, ingest.ErrNotFound) || (err == nil && src.PatientID != patientID) {
		abort(c, http.StatusNotFound, "NOT_FOUND", "document not found", nil)
		return nil, false
	}
	if err != nil {
		internalError(c, err)
		return nil, false
	}
	return src, true
}

// getDocumentContent returns the original file, decrypted, exactly as it was uploaded
func (s *Server) getDocumentContent(c *gin.Context) {
	src, ok := s.patientSource(c)
	if !ok {
		return
	}
	if !ingest.HasOriginal(src.StorageURI) {
		abort(c, http.StatusNotFound, "NO_ORIGINAL", "this entry was written as structured facts and has no file; read its facts", nil)
		return
	}
	data, err := s.deps.Artifacts.Get(c.Request.Context(), src.TenantID, src.ID)
	if err != nil {
		internalError(c, err)
		return
	}
	// Served as a download, never rendered: a document may hold active content
	c.Header("Content-Disposition", `attachment; filename="`+src.ID+`"`)
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, src.MimeType, data)
}

// listTags searches the tag ontology
func (s *Server) listTags(c *gin.Context) {
	q := &queryParams{values: c.Request.URL.Query()}
	in := mcp.ListTagsInput{Axis: q.get("axis"), Search: q.get("search"), ParentTag: q.get("parent_tag"),
		Limit: q.integer("limit"), Offset: q.integer("offset")}
	if err := q.check(); err != nil {
		abort(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error(), nil)
		return
	}
	out, terr := s.deps.Records.ListTags(in)
	if terr != nil {
		recordError(c, terr)
		return
	}
	c.JSON(http.StatusOK, out)
}

// CorrectionRequest corrects a fact; omitted fields keep the original's values
type CorrectionRequest struct {
	Reason     string                 `json:"reason"`
	RawName    string                 `json:"raw_name,omitempty"`
	Assertion  string                 `json:"assertion,omitempty"`
	Subject    string                 `json:"subject,omitempty"`
	Status     string                 `json:"status,omitempty"`
	Data       map[string]interface{} `json:"data,omitempty"`
	Tags       []string               `json:"tags,omitempty"`
	Confidence float64                `json:"confidence,omitempty"`
}

func (s *Server) correctFact(c *gin.Context) {
	patientID := decision(c).PatientID
	factID := c.Param("fact_id")
	var req CorrectionRequest
	if _, err := uuid.Parse(factID); err != nil {
		abort(c, http.StatusNotFound, mcp.CodeFactNotFound, "fact not found", nil)
		return
	}
	if !bindStrict(c, &req) {
		return
	}
	replacement := clinical.Fact{RawName: strings.TrimSpace(req.RawName), Data: req.Data, Tags: req.Tags,
		Confidence: req.Confidence, Assertion: req.Assertion, Subject: req.Subject, Status: req.Status}
	result, err := s.deps.Writer.CorrectFact(c.Request.Context(), decision(c).TenantID, patientID, restActor(c), factID, replacement, req.Reason)
	if err != nil {
		writeError(c, err, "fact")
		return
	}
	c.JSON(http.StatusCreated, gin.H{"fact_id": result.FactIDs[0], "superseded_fact_id": factID, "source_id": result.SourceID})
}

// LinkRequest links two facts of the patient
type LinkRequest struct {
	SourceFactID string  `json:"source_fact_id"`
	TargetFactID string  `json:"target_fact_id"`
	LinkType     string  `json:"link_type"`
	Rationale    string  `json:"rationale,omitempty"`
	Confidence   float64 `json:"confidence,omitempty"`
}

func (s *Server) linkFacts(c *gin.Context) {
	patientID := decision(c).PatientID
	var req LinkRequest
	if !bindStrict(c, &req) {
		return
	}
	for _, id := range []string{req.SourceFactID, req.TargetFactID} {
		if _, err := uuid.Parse(id); err != nil {
			abort(c, http.StatusNotFound, mcp.CodeFactNotFound, "fact not found", nil)
			return
		}
	}
	linkID, err := s.deps.Writer.LinkFacts(c.Request.Context(), decision(c).TenantID, patientID, restActor(c),
		req.SourceFactID, req.TargetFactID, req.LinkType, req.Rationale, req.Confidence)
	if err != nil {
		writeError(c, err, "fact")
		return
	}
	c.JSON(http.StatusCreated, gin.H{"link_id": linkID})
}

// RetractionRequest says why a link does not hold
type RetractionRequest struct {
	Reason string `json:"reason"`
}

func (s *Server) retractLink(c *gin.Context) {
	patientID := decision(c).PatientID
	linkID := c.Param("link_id")
	if _, err := uuid.Parse(linkID); err != nil {
		abort(c, http.StatusNotFound, mcp.CodeLinkNotFound, "link not found", nil)
		return
	}
	var req RetractionRequest
	if !bindStrict(c, &req) {
		return
	}
	if strings.TrimSpace(req.Reason) == "" {
		abort(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", "reason is required", nil)
		return
	}
	if err := s.deps.Writer.RetractLink(c.Request.Context(), decision(c).TenantID, patientID, restActor(c), linkID, req.Reason); err != nil {
		writeError(c, err, "link")
		return
	}
	c.JSON(http.StatusCreated, gin.H{"retracted_link_id": linkID})
}

// writeError maps write service errors; missing names what was not found
func writeError(c *gin.Context, err error, missing string) {
	var verr *ingest.ValidationError
	switch {
	case errors.As(err, &verr):
		details := map[string]interface{}{"problems": verr.Problems}
		if len(verr.UnknownTags) > 0 {
			details["unknown_tags"] = verr.UnknownTags
			details["suggestions"] = verr.Suggestions
		}
		if len(verr.UnknownLinks) > 0 {
			details["unknown_link_types"] = verr.UnknownLinks
		}
		if len(verr.ReviewReasons) > 0 {
			details["safety_rules"] = verr.ReviewReasons
		}
		abort(c, http.StatusUnprocessableEntity, "INVALID_FACTS", "the write failed validation; nothing was stored", details)
	case errors.Is(err, ingest.ErrNotFound):
		code := mcp.CodeFactNotFound
		if missing == "link" {
			code = mcp.CodeLinkNotFound
		}
		abort(c, http.StatusNotFound, code, missing+" not found for this patient", nil)
	case errors.Is(err, ingest.ErrConflict):
		abort(c, http.StatusConflict, "CONFLICT", err.Error(), nil)
	default:
		internalError(c, err)
	}
}

// bindStrict decodes a JSON body, refusing unknown fields: a mistyped field
// must not be silently ignored
func bindStrict(c *gin.Context, v interface{}) bool {
	dec := json.NewDecoder(io.LimitReader(c.Request.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		abort(c, http.StatusBadRequest, "INVALID_REQUEST", "invalid JSON body: "+jsonProblem(err), nil)
		return false
	}
	return true
}

// jsonProblem describes a decoding error without echoing request content
func jsonProblem(err error) string {
	var typeErr *json.UnmarshalTypeError
	switch {
	case errors.As(err, &typeErr):
		return "field " + typeErr.Field + " has the wrong type"
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		return strings.TrimPrefix(err.Error(), "json: ")
	default:
		return "malformed JSON"
	}
}
