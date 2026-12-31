package api

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/no-emr/platform/internal/mcp"
)

// RecordReader answers record queries. The MCP read tools implement it, so the
// API and agents see the same record with the same rules.
type RecordReader interface {
	GetFacts(ctx context.Context, tenantID string, in mcp.GetFactsInput) (*mcp.GetFactsOutput, *mcp.ToolError)
	GetRelatedFacts(ctx context.Context, tenantID string, in mcp.GetRelatedFactsInput) (*mcp.GetRelatedFactsOutput, *mcp.ToolError)
	GetTimeline(ctx context.Context, tenantID string, in mcp.GetTimelineInput) (*mcp.GetTimelineOutput, *mcp.ToolError)
	GetPatientSummary(ctx context.Context, tenantID string, in mcp.GetPatientSummaryInput) (*mcp.GetPatientSummaryOutput, *mcp.ToolError)
	ListTags(in mcp.ListTagsInput) (*mcp.ListTagsOutput, *mcp.ToolError)
}

// queryParams parses query parameters strictly: an unknown name or a malformed
// value fails the request, because a filter that is silently ignored returns
// the wrong part of a record
type queryParams struct {
	values url.Values
	known  []string
	err    error
}

func (q *queryParams) get(name string) string {
	q.known = append(q.known, name)
	if vs := q.values[name]; len(vs) > 1 {
		q.fail("%s given more than once", name)
	}
	return q.values.Get(name)
}

func (q *queryParams) fail(format string, args ...interface{}) {
	if q.err == nil {
		q.err = fmt.Errorf(format, args...)
	}
}

// list accepts repeated parameters and comma-separated values
func (q *queryParams) list(name string) []string {
	q.known = append(q.known, name)
	var out []string
	for _, v := range q.values[name] {
		for _, item := range strings.Split(v, ",") {
			if item = strings.TrimSpace(item); item != "" {
				out = append(out, item)
			}
		}
	}
	return out
}

func (q *queryParams) integer(name string) int {
	v := q.get(name)
	if v == "" {
		return 0
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		q.fail("%s must be a non-negative integer", name)
	}
	return n
}

func (q *queryParams) number(name string) float64 {
	v := q.get(name)
	if v == "" {
		return 0
	}
	n, err := strconv.ParseFloat(v, 64)
	if err != nil {
		q.fail("%s must be a number", name)
	}
	return n
}

// boolean returns nil when the parameter is absent
func (q *queryParams) boolean(name string) *bool {
	v := q.get(name)
	if v == "" {
		return nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		q.fail("%s must be true or false", name)
	}
	return &b
}

func (q *queryParams) flag(name string) bool {
	b := q.boolean(name)
	return b != nil && *b
}

// check returns the first problem, including parameters that were never asked for
func (q *queryParams) check() error {
	for name := range q.values {
		if !slices.Contains(q.known, name) {
			q.fail("unknown query parameter %q", name)
		}
	}
	return q.err
}

// readRecord runs one record query: parse builds the input, run answers it
func readRecord[In, Out any](c *gin.Context, parse func(q *queryParams, patientID string) In, run func(context.Context, string, In) (*Out, *mcp.ToolError)) {
	q := &queryParams{values: c.Request.URL.Query()}
	in := parse(q, decision(c).PatientID)
	if err := q.check(); err != nil {
		abort(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error(), nil)
		return
	}
	out, terr := run(c.Request.Context(), decision(c).TenantID, in)
	if terr != nil {
		recordError(c, terr)
		return
	}
	c.JSON(http.StatusOK, out)
}

// recordError maps a query error to a response with the same code
func recordError(c *gin.Context, terr *mcp.ToolError) {
	switch terr.Code {
	case mcp.CodePatientNotFound, mcp.CodeFactNotFound:
		abort(c, http.StatusNotFound, terr.Code, terr.Message, terr.Details)
	case mcp.CodeDatabaseError:
		internalError(c, terr)
	default:
		abort(c, http.StatusBadRequest, terr.Code, terr.Message, terr.Details)
	}
}

func (s *Server) getFacts(c *gin.Context) {
	readRecord(c, func(q *queryParams, patientID string) mcp.GetFactsInput {
		return mcp.GetFactsInput{
			PatientID: patientID, FactTypes: q.list("fact_types"),
			TagsAny: q.list("tags_any"), TagsAll: q.list("tags_all"), TagsExclude: q.list("tags_exclude"),
			StartDate: q.get("start_date"), EndDate: q.get("end_date"), MinConfidence: q.number("min_confidence"),
			IncludeSuperseded: q.flag("include_superseded"), IncludeHistorical: q.boolean("include_historical"),
			IncludeNegated: q.flag("include_negated"), Assertions: q.list("assertions"), NeedsReview: q.flag("needs_review"),
			OrderBy: q.get("order_by"), IncludeLinks: q.flag("include_links"),
			Limit: q.integer("limit"), Offset: q.integer("offset"),
		}
	}, s.deps.Records.GetFacts)
}

func (s *Server) getRelatedFacts(c *gin.Context) {
	factID := c.Param("fact_id")
	if _, err := uuid.Parse(factID); err != nil {
		abort(c, http.StatusNotFound, mcp.CodeFactNotFound, "fact not found", nil)
		return
	}
	readRecord(c, func(q *queryParams, patientID string) mcp.GetRelatedFactsInput {
		return mcp.GetRelatedFactsInput{PatientID: patientID, FactID: factID, LinkTypes: q.list("link_types"),
			Direction: q.get("direction"), Depth: q.integer("depth")}
	}, s.deps.Records.GetRelatedFacts)
}

func (s *Server) getTimeline(c *gin.Context) {
	readRecord(c, func(q *queryParams, patientID string) mcp.GetTimelineInput {
		return mcp.GetTimelineInput{PatientID: patientID, OrganSystems: q.list("organ_systems"), FactTypes: q.list("fact_types"),
			StartDate: q.get("start_date"), EndDate: q.get("end_date"), GroupBy: q.get("group_by")}
	}, s.deps.Records.GetTimeline)
}

func (s *Server) getPatientSummary(c *gin.Context) {
	readRecord(c, func(q *queryParams, patientID string) mcp.GetPatientSummaryInput {
		return mcp.GetPatientSummaryInput{PatientID: patientID, Sections: q.list("sections"), LabLookbackDays: q.integer("lab_lookback_days")}
	}, s.deps.Records.GetPatientSummary)
}
