package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.uber.org/zap"

	"github.com/no-emr/platform/internal/access"
	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/pkg/logger"
)

// Session is the authenticated caller of a tool
type Session struct {
	// TenantID and Scopes are set for keys; for a signed-in person the
	// tenant comes from the access decision for the record the call names
	TenantID string
	Scopes   []string
	// PrincipalID is set for a signed-in person or app
	PrincipalID string
	SignedInAt  time.Time
	// ActorID identifies the key or token (recorded on writes); never PHI
	ActorID string
	// decision is the access decision for the record the call names
	decision *access.Decision
}

// Caller is the session as the access service sees it
func (s Session) Caller() access.Caller {
	if s.PrincipalID != "" {
		c := access.Person(s.PrincipalID)
		c.SignedInAt = s.SignedInAt
		return c
	}
	return access.Key(s.ActorID, s.TenantID, s.Scopes)
}

// Actor is the write provenance recorded on facts and links, decided by the
// access service: agent, or clinician for clinician credentials
func (s Session) Actor() ingest.Actor {
	d := s.decision
	if d == nil {
		d = &access.Decision{TenantID: s.TenantID, Caller: s.Caller()}
	}
	return d.Actor(ingest.OriginAgent)
}

// Authorizer decides whether a caller may do an action on a record, writing
// the access log for reads (implemented by access.Service)
type Authorizer interface {
	Authorize(ctx context.Context, caller access.Caller, action access.Action, req access.Request) (*access.Decision, error)
}

// recordInput is a tool input that names a record, and what it opens
type recordInput interface {
	record() string
	target() string
}

// SessionFunc returns the authenticated session for a tool call
type SessionFunc func(ctx context.Context, req *mcp.CallToolRequest) (Session, error)

// ErrUnauthenticated is returned when the session carries no tenant
var ErrUnauthenticated = errors.New("session is not authenticated to a tenant")

// FixedSession authenticates every call as tenantID with scopes (stdio: the process owner is the operator)
func FixedSession(tenantID string, scopes []string) SessionFunc {
	return func(context.Context, *mcp.CallToolRequest) (Session, error) {
		if tenantID == "" {
			return Session{}, ErrUnauthenticated
		}
		return Session{TenantID: tenantID, Scopes: scopes, ActorID: "stdio"}, nil
	}
}

// TokenSession reads the session the bearer token verifier placed in TokenInfo
func TokenSession() SessionFunc {
	return func(_ context.Context, req *mcp.CallToolRequest) (Session, error) {
		if req.Extra == nil || req.Extra.TokenInfo == nil {
			return Session{}, ErrUnauthenticated
		}
		info := req.Extra.TokenInfo
		if principalID, _ := info.Extra["principal_id"].(string); principalID != "" {
			at, _ := info.Extra["signed_in_at"].(int64)
			return Session{PrincipalID: principalID, SignedInAt: time.Unix(at, 0), ActorID: "principal:" + principalID}, nil
		}
		tenantID, _ := info.Extra["tenant_id"].(string)
		if tenantID == "" {
			return Session{}, ErrUnauthenticated
		}
		return Session{TenantID: tenantID, Scopes: info.Scopes, ActorID: info.UserID}, nil
	}
}

// NewServer builds the MCP server. Every tool that names a record asks authz
// first, which writes the access log for reads; a nil authz refuses them all.
// Write tools are registered only when tools has a writer.
// HTTPHandler serves the server over Streamable HTTP, stateless: no session
// lives in one instance's memory, so any instance behind a load balancer or
// Cloud Run can answer any request. Every request carries its own bearer
// token, and no tool calls back to the client.
func HTTPHandler(server *mcp.Server) http.Handler {
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{Stateless: true})
}

func NewServer(tools *Tools, sessions SessionFunc, authz Authorizer, version string) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "noemr", Title: "NoEMR clinical facts", Version: version}, nil)
	r := registrar{server: server, sessions: sessions, tools: tools, authz: authz}

	addTagTool(r, "list_tags",
		"List canonical NoEMR ontology tags with definitions. Use to find valid tags for get_facts filters. Filter by axis (FACT, ORGAN, MEDCLASS, COND, SYMPTOM, PROC, EVENT, LAB, VITAL, ASSERT, TEMP, SEV, SOCIAL, DEMO, ALLERGEN), text search, or parent_tag (returns descendants).",
		func(_ context.Context, _ Session, in ListTagsInput) (any, *ToolError) { return tools.ListTags(in) })

	addTool(r, access.ActionRead, "get_facts",
		"Query a patient's structured clinical facts (medications, conditions, labs, vitals, allergies, ...) by fact type, tags, date range and confidence. Tag filters include descendant tags (MEDCLASS_ANTIBIOTIC matches penicillins). Superseded (corrected) facts and negated facts are excluded by default. Set include_links to also get the graph edges between facts.",
		func(ctx context.Context, s Session, in GetFactsInput) (any, *ToolError) {
			return tools.GetFacts(ctx, s.TenantID, in)
		})

	addTool(r, access.ActionRead, "get_related_facts",
		"Walk the patient's fact graph from one fact: why a drug was started (indicated_for), what it needs caution for (caution_due_to), what findings show a condition (manifested_by), side effects, causes. Returns the facts and links within 1-3 hops. Links follow corrections to the latest fact version.",
		func(ctx context.Context, s Session, in GetRelatedFactsInput) (any, *ToolError) {
			return tools.GetRelatedFacts(ctx, s.TenantID, in)
		})

	addTool(r, access.ActionRead, "get_timeline",
		"Chronological timeline of a patient's facts, grouped by day, week, month or year. Filter by organ systems (ORGAN_* tags, descendants included), fact types and date range. Returns at most 500 events; truncated=true means narrow the range.",
		func(ctx context.Context, s Session, in GetTimelineInput) (any, *ToolError) {
			return tools.GetTimeline(ctx, s.TenantID, in)
		})

	addTool(r, access.ActionRead, "get_patient_summary",
		"Current state of a patient: active conditions, current medications and allergies (derived from the latest observation of each), plus recent labs/vitals and optional history sections. Use at the start of a conversation about a patient.",
		func(ctx context.Context, s Session, in GetPatientSummaryInput) (any, *ToolError) {
			return tools.GetPatientSummary(ctx, s.TenantID, in)
		})

	if tools.writer != nil {
		registerWriteTools(r)
	}
	return server
}

type registrar struct {
	server   *mcp.Server
	sessions SessionFunc
	tools    *Tools
	authz    Authorizer
}

// addTagTool registers a tool that reads the ontology, not a record: any
// authenticated session may call it
func addTagTool[In any](r registrar, name, description string, run func(context.Context, Session, In) (any, *ToolError)) {
	mcp.AddTool(r.server, &mcp.Tool{Name: name, Description: description, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
			return respond(ctx, name, func() (any, *ToolError) {
				session, err := r.sessions(ctx, req)
				if err != nil {
					return nil, unauthenticated()
				}
				// The ontology is not record data; a person has no tenant to count it against
				if session.PrincipalID == "" {
					if terr := r.tools.allow(ctx, session.TenantID); terr != nil {
						return nil, terr
					}
				}
				return run(ctx, session, in)
			})
		})
}

// addTool registers a tool on a record. The access service decides before the
// tool runs; the tool then works on the decided record only.
func addTool[In recordInput](r registrar, action access.Action, name, description string, run func(context.Context, Session, In) (any, *ToolError)) {
	annotations := &mcp.ToolAnnotations{ReadOnlyHint: action == access.ActionRead}
	mcp.AddTool(r.server, &mcp.Tool{Name: name, Description: description, Annotations: annotations},
		func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
			return respond(ctx, name, func() (any, *ToolError) {
				session, err := r.sessions(ctx, req)
				if err != nil {
					return nil, unauthenticated()
				}
				if r.authz == nil {
					return nil, &ToolError{Code: CodeForbidden, Message: "record access is not configured"}
				}
				d, err := r.authz.Authorize(ctx, session.Caller(), action, access.Request{
					PatientID: in.record(), Resource: "mcp:" + name, TargetID: in.target()})
				switch {
				case errors.Is(err, access.ErrNotFound):
					return nil, &ToolError{Code: CodePatientNotFound, Message: "patient not found"}
				case errors.Is(err, access.ErrForbidden):
					return nil, &ToolError{Code: CodeForbidden, Message: "this credential may not do this with the record"}
				case err != nil:
					return nil, dbError(err)
				}
				session.TenantID, session.decision = d.TenantID, d
				if terr := r.tools.allow(ctx, d.TenantID); terr != nil {
					return nil, terr
				}
				return run(ctx, session, in)
			})
		})
}

// respond runs a tool, logs IDs and latency only, and maps ToolErrors to
// {"error": {...}} results with isError set
func respond(ctx context.Context, name string, run func() (any, *ToolError)) (*mcp.CallToolResult, any, error) {
	start := time.Now()
	out, terr := run()
	if terr != nil {
		logger.InfoCtx(ctx, "mcp tool call failed",
			zap.String("tool", name), zap.String("code", terr.Code), zap.Duration("duration", time.Since(start)))
		body, _ := json.Marshal(map[string]*ToolError{"error": terr})
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: string(body)}}}, nil, nil
	}
	logger.InfoCtx(ctx, "mcp tool call", zap.String("tool", name), zap.Duration("duration", time.Since(start)))
	return nil, out, nil
}

func unauthenticated() *ToolError {
	return &ToolError{Code: CodeUnauthenticated, Message: ErrUnauthenticated.Error()}
}

func (in GetFactsInput) record() string          { return in.PatientID }
func (in GetFactsInput) target() string          { return "" }
func (in GetRelatedFactsInput) record() string   { return in.PatientID }
func (in GetRelatedFactsInput) target() string   { return in.FactID }
func (in GetTimelineInput) record() string       { return in.PatientID }
func (in GetTimelineInput) target() string       { return "" }
func (in GetPatientSummaryInput) record() string { return in.PatientID }
func (in GetPatientSummaryInput) target() string { return "" }
func (in RecordFactInput) record() string        { return in.PatientID }
func (in RecordFactInput) target() string        { return "" }
func (in CorrectFactInput) record() string       { return in.PatientID }
func (in CorrectFactInput) target() string       { return in.FactID }
func (in LinkFactsInput) record() string         { return in.PatientID }
func (in LinkFactsInput) target() string         { return "" }
func (in RetractLinkInput) record() string       { return in.PatientID }
func (in RetractLinkInput) target() string       { return in.LinkID }
