package mcp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/no-emr/platform/internal/access"
)

type fakeSignIn struct{}

func (fakeSignIn) Verify(_ context.Context, raw string) (*access.Identity, error) {
	if raw == "header.good.signature" {
		return &access.Identity{Issuer: "https://issuer.test", Subject: "alice", AuthenticatedAt: time.Unix(1700000000, 0)}, nil
	}
	return nil, access.ErrInvalidToken
}

func (fakeSignIn) SignIn(_ context.Context, issuer, subject string) (string, error) {
	return "pr-" + subject, nil
}

// personAuthz holds one grant: principal pr-alice is a caregiver of p1 in t1
type personAuthz struct{ callers []access.Caller }

func (f *personAuthz) Authorize(_ context.Context, c access.Caller, a access.Action, req access.Request) (*access.Decision, error) {
	f.callers = append(f.callers, c)
	if c.PrincipalID != "pr-alice" || req.PatientID != "p1" {
		return nil, access.ErrNotFound
	}
	if a != access.ActionRead && a != access.ActionWrite {
		return nil, access.ErrForbidden
	}
	return &access.Decision{TenantID: "t1", PatientID: "p1", GrantID: "g1", Role: access.RoleCaregiver, Caller: c}, nil
}

func TestSignInOverMCP(t *testing.T) {
	ctx := context.Background()
	verifier, err := NewTokenVerifier(nil, fakeKeyAuth{}, &SignIn{Verifier: fakeSignIn{}, Principals: fakeSignIn{}})
	if err != nil {
		t.Fatal(err)
	}
	info, err := verifier(ctx, "header.good.signature", nil)
	if err != nil || info.Extra["principal_id"] != "pr-alice" || info.Extra["tenant_id"] != nil || info.UserID != "principal:pr-alice" {
		t.Fatalf("sign-in token = %+v, %v", info, err)
	}
	if _, err := verifier(ctx, "header.bad.signature", nil); !errors.Is(err, auth.ErrInvalidToken) {
		t.Errorf("bad sign-in token: %v", err)
	}
	// Keys still work beside sign-in
	if info, err := verifier(ctx, "nmr_good", nil); err != nil || info.Extra["tenant_id"] != "t1" {
		t.Errorf("key = %+v, %v", info, err)
	}

	writer := &fakeWriter{}
	tools := newTools(t, graphFacts()).WithWriter(writer)
	authz := &personAuthz{}
	server := NewServer(tools, TokenSession(), authz, "test")
	srv := httptest.NewServer(auth.RequireBearerToken(verifier, nil)(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)))
	defer srv.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "signin-test", Version: "0"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: srv.URL,
		HTTPClient: &http.Client{Transport: bearerTransport{"header.good.signature"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	// The person reads through their grant, never a tenant of their own
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "get_facts", Arguments: map[string]any{"patient_id": "p1"}})
	if err != nil || res.IsError {
		t.Fatalf("get_facts = %+v, %v", res, err)
	}
	c := authz.callers[len(authz.callers)-1]
	if c.PrincipalID != "pr-alice" || c.TenantID != "" || len(c.Scopes) != 0 || !c.SignedInAt.Equal(time.Unix(1700000000, 0)) {
		t.Errorf("caller = %+v", c)
	}
	// Another record is not found; writes are recorded as the person
	if res, _ := session.CallTool(ctx, &mcp.CallToolParams{Name: "get_facts", Arguments: map[string]any{"patient_id": "p2"}}); !res.IsError {
		t.Error("read a record without a grant")
	}
	res, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "link_facts", Arguments: map[string]any{
		"patient_id": "p1", "source_fact_id": "m1", "target_fact_id": "c1", "link_type": "indicated_for"}})
	if err != nil || res.IsError {
		t.Fatalf("link_facts = %+v, %v", res, err)
	}
	if writer.actor.ID != "principal:pr-alice" || writer.actor.Origin != access.OriginPerson {
		t.Errorf("actor = %+v", writer.actor)
	}
	// The ontology needs no record
	if res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_tags", Arguments: map[string]any{"search": "metformin"}}); err != nil || res.IsError {
		t.Errorf("list_tags = %+v, %v", res, err)
	}
}

func TestResourceMetadata(t *testing.T) {
	m := ResourceMetadata("https://noemr.example/mcp", []string{"https://issuer.test"})
	if m.Resource != "https://noemr.example/mcp" || len(m.AuthorizationServers) != 1 || m.AuthorizationServers[0] != "https://issuer.test" {
		t.Errorf("metadata = %+v", m)
	}
}
