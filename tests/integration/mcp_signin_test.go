//go:build integration

package integration

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/auth"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/internal/mcp"
)

type bearer struct{ token string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

// TestPeopleOverMCP: a signed-in person reaches a record over MCP only
// through a grant, and every read is in the record's access log
func TestPeopleOverMCP(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	p := newPeople(t, e)
	alice, bob, carol := p.token("mcp-alice"), p.token("mcp-bob"), p.token("mcp-carol")
	patientID := p.json(alice, "POST", "/v1/patients", `{"role":"owner"}`)["patient_id"].(string)
	base := "/v1/patients/" + patientID
	p.json(alice, "POST", base+"/facts", `{"facts":[{"fact_type":"FACT_CONDITION","raw_name":"Asthma","assertion":"present","status":"active","tags":["FACT_CONDITION"],"confidence":0.9}]}`)
	bobID := p.json(bob, "GET", "/v1/me", "")["principal_id"].(string)
	p.json(alice, "POST", base+"/grants", `{"principal_id":"`+bobID+`","role":"viewer"}`)
	p.json(carol, "GET", "/v1/me", "")

	verifier, err := mcp.NewTokenVerifier(nil, nil, &mcp.SignIn{Verifier: p.verifier, Principals: p.access})
	if err != nil {
		t.Fatal(err)
	}
	tools := mcp.NewTools(e.facts, e.patients, e.ontology).WithWriter(ingest.NewWriteService(e.db, e.facts, e.ontology).WithSealer(e.vault))
	server := mcp.NewServer(tools, mcp.TokenSession(), p.access, "test")
	srv := httptest.NewServer(auth.RequireBearerToken(verifier, nil)(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil)))
	defer srv.Close()
	connect := func(token string) *sdk.ClientSession {
		c := sdk.NewClient(&sdk.Implementation{Name: "itest", Version: "0"}, nil)
		s, err := c.Connect(ctx, &sdk.StreamableClientTransport{Endpoint: srv.URL, HTTPClient: &http.Client{Transport: bearer{token}}}, nil)
		if err != nil {
			t.Fatalf("connect: %v", err)
		}
		return s
	}
	call := func(s *sdk.ClientSession, tool string) *sdk.CallToolResult {
		res, err := s.CallTool(ctx, &sdk.CallToolParams{Name: tool, Arguments: map[string]any{"patient_id": patientID}})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	text := func(res *sdk.CallToolResult) string {
		var b strings.Builder
		for _, c := range res.Content {
			if tc, ok := c.(*sdk.TextContent); ok {
				b.WriteString(tc.Text)
			}
		}
		return b.String()
	}

	// The viewer reads; the stranger finds nothing
	viewer := connect(bob)
	defer viewer.Close()
	if res := call(viewer, "get_facts"); res.IsError || !strings.Contains(text(res), "Asthma") {
		t.Errorf("viewer get_facts = %s", text(res))
	}
	stranger := connect(carol)
	defer stranger.Close()
	if res := call(stranger, "get_facts"); !res.IsError || !strings.Contains(text(res), "PATIENT_NOT_FOUND") {
		t.Errorf("stranger get_facts = %s", text(res))
	}
	// A viewer cannot write
	res, err := viewer.CallTool(ctx, &sdk.CallToolParams{Name: "record_fact", Arguments: map[string]any{"patient_id": patientID,
		"fact_type": "FACT_CONDITION", "raw_name": "Eczema", "assertion": "present", "status": "active", "tags": []string{"FACT_CONDITION"}, "confidence": 0.9}})
	if err != nil || !res.IsError || !strings.Contains(text(res), "FORBIDDEN") {
		t.Errorf("viewer record_fact = %v %v", text(res), err)
	}
	// The read is logged, as the person
	if log := p.do(alice, "GET", base+"/access-log", "", nil).Body.String(); !strings.Contains(log, `"actor":"principal:`+bobID+`"`) || !strings.Contains(log, `"resource":"mcp:get_facts"`) {
		t.Errorf("access log = %s", log)
	}
	// A revoked grant stops the next call
	grants := p.json(alice, "GET", base+"/grants", "")["grants"].([]interface{})
	for _, g := range grants {
		if m := g.(map[string]interface{}); m["principal_id"] == bobID {
			p.json(alice, "POST", base+"/grants/"+m["grant_id"].(string)+"/revocation", "")
		}
	}
	if res := call(viewer, "get_facts"); !res.IsError {
		t.Error("read after the grant was revoked")
	}
}
