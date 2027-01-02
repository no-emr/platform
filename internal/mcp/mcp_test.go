package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"net/http"
	"net/http/httptest"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/internal/tenant"
	"github.com/no-emr/platform/pkg/db"
	"github.com/no-emr/platform/pkg/logger"
)

type fakeFacts struct {
	lastQuery clinical.FactQuery
	meds      []clinical.StoredFact
	conds     []clinical.StoredFact
	allergies []clinical.StoredFact
	extra     []clinical.StoredFact
	links     []clinical.StoredLink
}

func (f *fakeFacts) InsertFacts(context.Context, db.Tx, string, string, string, []clinical.NewFact) ([]string, error) {
	return nil, nil
}

func (f *fakeFacts) InsertLinks(context.Context, db.Tx, string, string, []clinical.NewLink) error {
	return nil
}
func (f *fakeFacts) LinksFor(_ context.Context, _, _ string, ids []string) ([]clinical.StoredLink, error) {
	var out []clinical.StoredLink
	for _, l := range f.links {
		for _, id := range ids {
			if l.SourceFactID == id || l.TargetFactID == id {
				out = append(out, l)
				break
			}
		}
	}
	return out, nil
}
func (f *fakeFacts) FactsByID(_ context.Context, _, _ string, ids []string) ([]clinical.StoredFact, error) {
	var out []clinical.StoredFact
	all := append(append(append([]clinical.StoredFact{}, f.meds...), f.conds...), f.extra...)
	for _, id := range ids {
		for _, fact := range all {
			if fact.FactID == id {
				out = append(out, fact)
			}
		}
	}
	return out, nil
}

func (f *fakeFacts) QueryFacts(_ context.Context, q clinical.FactQuery) ([]clinical.StoredFact, int, error) {
	f.lastQuery = q
	return f.meds, len(f.meds), nil
}
func (f *fakeFacts) CurrentMedications(context.Context, string, string) ([]clinical.StoredFact, error) {
	return f.meds, nil
}
func (f *fakeFacts) ActiveConditions(context.Context, string, string) ([]clinical.StoredFact, error) {
	return f.conds, nil
}
func (f *fakeFacts) Allergies(context.Context, string, string) ([]clinical.StoredFact, error) {
	return f.allergies, nil
}

type fakePatients struct{ tenant, patient string }

func (p fakePatients) Exists(_ context.Context, tenantID, patientID string) (bool, error) {
	return tenantID == p.tenant && patientID == p.patient, nil
}

func newTools(t *testing.T, facts *fakeFacts) *Tools {
	t.Helper()
	if err := logger.Initialize("production"); err != nil {
		t.Fatal(err)
	}
	o, err := clinical.LoadOntology("../../ontology/tags.json")
	if err != nil {
		t.Fatal(err)
	}
	return &Tools{facts: facts, patients: fakePatients{"t1", "p1"}, ontology: o, now: time.Now}
}

func TestListTags(t *testing.T) {
	tools := newTools(t, &fakeFacts{})
	out, terr := tools.ListTags(ListTagsInput{Axis: "fact"})
	if terr != nil || out.TotalCount != 16 {
		t.Fatalf("FACT axis = %+v, %v", out, terr)
	}
	out, _ = tools.ListTags(ListTagsInput{ParentTag: "MEDCLASS_BETA_LACTAM"})
	ids := []string{}
	for _, tag := range out.Tags {
		ids = append(ids, tag.TagID)
	}
	if !strings.Contains(strings.Join(ids, ","), "MEDCLASS_AMINOPENICILLIN") || strings.Contains(strings.Join(ids, ","), "MEDCLASS_BETA_LACTAM,") {
		t.Errorf("descendants = %v", ids)
	}
	out, _ = tools.ListTags(ListTagsInput{Search: "warfarin", Limit: 1})
	if out.TotalCount == 0 || len(out.Tags) != 1 {
		t.Errorf("search = %+v", out)
	}
	if _, terr := tools.ListTags(ListTagsInput{ParentTag: "NOPE_TAG"}); terr == nil || terr.Code != CodeInvalidTag {
		t.Errorf("invalid parent = %v", terr)
	}
}

func TestGetFacts_ExpandsTagsAndValidates(t *testing.T) {
	facts := &fakeFacts{}
	tools := newTools(t, facts)
	ctx := context.Background()

	if _, terr := tools.GetFacts(ctx, "t1", GetFactsInput{PatientID: "p1", TagsAny: []string{"MEDCLASS_ANTIBIOTIC"}, TagsAll: []string{"ORGAN_CARDIAC"}}); terr != nil {
		t.Fatal(terr)
	}
	if !containsTag(facts.lastQuery.TagsAny, "MEDCLASS_AMINOPENICILLIN") || len(facts.lastQuery.TagsAllGroups) != 1 {
		t.Errorf("query = %+v", facts.lastQuery)
	}
	if facts.lastQuery.TenantID != "t1" {
		t.Error("tenant must come from the session")
	}

	cases := []struct {
		in   GetFactsInput
		code string
	}{
		{GetFactsInput{PatientID: "p2"}, CodePatientNotFound},
		{GetFactsInput{PatientID: "p1", FactTypes: []string{"ORGAN_RENAL"}}, CodeInvalidTag},
		{GetFactsInput{PatientID: "p1", StartDate: "2026-02-01", EndDate: "2026-01-01"}, CodeInvalidDateRange},
		{GetFactsInput{PatientID: "p1", StartDate: "01/02/2026"}, CodeInvalidArgument},
		{GetFactsInput{PatientID: "p1", OrderBy: "ts; DROP TABLE"}, CodeInvalidArgument},
		{GetFactsInput{PatientID: ""}, CodeInvalidArgument},
	}
	for _, c := range cases {
		if _, terr := tools.GetFacts(ctx, "t1", c.in); terr == nil || terr.Code != c.code {
			t.Errorf("GetFacts(%+v) = %v, want %s", c.in, terr, c.code)
		}
	}
	// Another tenant cannot reach the patient
	if _, terr := tools.GetFacts(ctx, "t2", GetFactsInput{PatientID: "p1"}); terr == nil || terr.Code != CodePatientNotFound {
		t.Errorf("cross-tenant = %v", terr)
	}
}

func TestTokenVerifier(t *testing.T) {
	verifier, err := NewTokenVerifier([]string{HashToken("secret-1") + ":tenant-a", HashToken("secret-2") + ":tenant-b:read+write"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	info, err := verifier(context.Background(), "secret-1", nil)
	if err != nil || info.Extra["tenant_id"] != "tenant-a" || strings.Join(info.Scopes, ",") != "read" {
		t.Errorf("valid token = %+v, %v", info, err)
	}
	info, _ = verifier(context.Background(), "secret-2", nil)
	if strings.Join(info.Scopes, ",") != "read,write" {
		t.Errorf("scoped token = %+v", info)
	}
	if _, err := verifier(context.Background(), "wrong", nil); err == nil {
		t.Error("wrong token accepted")
	}
	if _, err := NewTokenVerifier([]string{"short:tenant"}, nil, nil); err == nil {
		t.Error("malformed entry accepted")
	}
	if _, err := NewTokenVerifier([]string{HashToken("x") + ":t:admin"}, nil, nil); err == nil {
		t.Error("unknown scope accepted")
	}
	if _, err := NewTokenVerifier(nil, nil, nil); err == nil {
		t.Error("empty configuration accepted")
	}
}

func TestServer_InMemoryRoundTrip(t *testing.T) {
	ctx := context.Background()
	tools := newTools(t, &fakeFacts{})
	server := NewServer(tools, FixedSession("t1", []string{"read"}), &fakeAuthz{}, "test")

	serverT, clientT := mcp.NewInMemoryTransports()
	if _, err := server.Connect(ctx, serverT, nil); err != nil {
		t.Fatal(err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0"}, nil)
	session, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	list, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
		if _, hasTenant := tool.InputSchema.(map[string]any)["properties"].(map[string]any)["tenant_id"]; hasTenant {
			t.Errorf("tool %s accepts tenant_id as an argument", tool.Name)
		}
	}
	if strings.Join(names, ",") != "get_facts,get_patient_summary,get_related_facts,get_timeline,list_tags" {
		t.Errorf("tools = %v", names)
	}

	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_tags", Arguments: map[string]any{"axis": "SEV"}})
	if err != nil || res.IsError {
		t.Fatalf("list_tags = %+v, %v", res, err)
	}
	var out ListTagsOutput
	text := res.Content[0].(*mcp.TextContent).Text
	if err := json.Unmarshal([]byte(text), &out); err != nil || out.TotalCount != 6 {
		t.Errorf("list_tags output = %s", text)
	}

	res, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "get_facts", Arguments: map[string]any{"patient_id": "p1", "tags_any": []string{"BOGUS_TAG"}}})
	if err != nil || !res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, `"code":"INVALID_TAG"`) {
		t.Errorf("invalid tag result = %+v, %v", res, err)
	}

	// Unauthenticated session
	anon := NewServer(tools, TokenSession(), &fakeAuthz{}, "test")
	sT, cT := mcp.NewInMemoryTransports()
	if _, err := anon.Connect(ctx, sT, nil); err != nil {
		t.Fatal(err)
	}
	anonSession, _ := client.Connect(ctx, cT, nil)
	defer anonSession.Close()
	res, err = anonSession.CallTool(ctx, &mcp.CallToolParams{Name: "get_facts", Arguments: map[string]any{"patient_id": "p1"}})
	if err != nil || !res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, CodeUnauthenticated) {
		t.Errorf("unauthenticated result = %+v, %v", res, err)
	}
}

func containsTag(list []string, tag string) bool {
	for _, v := range list {
		if v == tag {
			return true
		}
	}
	return false
}

func graphFacts() *fakeFacts {
	return &fakeFacts{
		meds: []clinical.StoredFact{{FactID: "m1", FactType: "FACT_MEDICATION", RawName: "Metformin", Tags: []string{"FACT_MEDICATION", "MEDCLASS_BIGUANIDE"}}},
		conds: []clinical.StoredFact{
			{FactID: "c1", FactType: "FACT_CONDITION", RawName: "Type 2 diabetes", Tags: []string{"FACT_CONDITION"}},
			{FactID: "c2", FactType: "FACT_CONDITION", RawName: "CKD", Tags: []string{"FACT_CONDITION"}},
		},
		extra: []clinical.StoredFact{{FactID: "l1", FactType: "FACT_LAB", RawName: "eGFR 35", Tags: []string{"FACT_LAB"}}},
		links: []clinical.StoredLink{
			{LinkID: "k1", SourceFactID: "m1", TargetFactID: "c1", Type: "indicated_for"},
			{LinkID: "k2", SourceFactID: "m1", TargetFactID: "l1", Type: "caution_due_to", Rationale: "renal clearance"},
			{LinkID: "k3", SourceFactID: "c2", TargetFactID: "l1", Type: "manifested_by"},
		},
	}
}

func TestGetRelatedFacts(t *testing.T) {
	tools := newTools(t, graphFacts())
	ctx := context.Background()

	one, terr := tools.GetRelatedFacts(ctx, "t1", GetRelatedFactsInput{PatientID: "p1", FactID: "m1"})
	if terr != nil || len(one.Facts) != 3 || len(one.Links) != 2 {
		t.Fatalf("depth 1 = %+v, %v", one, terr)
	}
	two, _ := tools.GetRelatedFacts(ctx, "t1", GetRelatedFactsInput{PatientID: "p1", FactID: "m1", Depth: 2})
	if len(two.Facts) != 4 || len(two.Links) != 3 {
		t.Errorf("depth 2 facts=%d links=%d", len(two.Facts), len(two.Links))
	}
	filtered, _ := tools.GetRelatedFacts(ctx, "t1", GetRelatedFactsInput{PatientID: "p1", FactID: "m1", LinkTypes: []string{"caution_due_to"}})
	if len(filtered.Links) != 1 || filtered.Links[0].Inverse != "warrants_caution_for" {
		t.Errorf("filtered = %+v", filtered.Links)
	}
	incoming, _ := tools.GetRelatedFacts(ctx, "t1", GetRelatedFactsInput{PatientID: "p1", FactID: "l1", Direction: "incoming"})
	if len(incoming.Facts) != 3 {
		t.Errorf("incoming facts = %d", len(incoming.Facts))
	}
	outgoing, _ := tools.GetRelatedFacts(ctx, "t1", GetRelatedFactsInput{PatientID: "p1", FactID: "l1", Direction: "outgoing"})
	if len(outgoing.Facts) != 1 {
		t.Errorf("outgoing facts = %d", len(outgoing.Facts))
	}
	for _, bad := range []GetRelatedFactsInput{
		{PatientID: "p1", FactID: "m1", Depth: 4},
		{PatientID: "p1", FactID: "m1", Direction: "sideways"},
		{PatientID: "p1", FactID: "m1", LinkTypes: []string{"related_to"}},
		{PatientID: "p1", FactID: "nope"},
	} {
		if _, terr := tools.GetRelatedFacts(ctx, "t1", bad); terr == nil {
			t.Errorf("GetRelatedFacts(%+v) should fail", bad)
		}
	}
}

type fakeWriter struct {
	actor   ingest.Actor
	facts   []clinical.Fact
	replace clinical.Fact
	err     error
}

func (w *fakeWriter) RecordFacts(_ context.Context, _, _ string, actor ingest.Actor, _, _, _ string, facts []clinical.Fact) (*ingest.RecordResult, error) {
	w.actor, w.facts = actor, facts
	if w.err != nil {
		return nil, w.err
	}
	return &ingest.RecordResult{SourceID: "src", FactIDs: []string{"f-new"}, LinksStored: len(facts[0].Links)}, nil
}
func (w *fakeWriter) CorrectFact(_ context.Context, _, _ string, actor ingest.Actor, _ string, r clinical.Fact, _ string) (*ingest.RecordResult, error) {
	w.actor, w.replace = actor, r
	return &ingest.RecordResult{SourceID: "src", FactIDs: []string{"f-v2"}}, w.err
}
func (w *fakeWriter) LinkFacts(_ context.Context, _, _ string, actor ingest.Actor, _, _, _, _ string, _ float64) (string, error) {
	w.actor = actor
	return "link-1", w.err
}
func (w *fakeWriter) RetractLink(_ context.Context, _, _ string, actor ingest.Actor, _, _ string) error {
	w.actor = actor
	return w.err
}

func TestWriteTools_ScopesAndOrigin(t *testing.T) {
	ctx := context.Background()
	writer := &fakeWriter{}
	tools := newTools(t, graphFacts()).WithWriter(writer)

	call := func(scopes []string, name string, args map[string]any) *mcp.CallToolResult {
		t.Helper()
		server := NewServer(tools, FixedSession("t1", scopes), &fakeAuthz{}, "test")
		sT, cT := mcp.NewInMemoryTransports()
		if _, err := server.Connect(ctx, sT, nil); err != nil {
			t.Fatal(err)
		}
		session, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "0"}, nil).Connect(ctx, cT, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	text := func(r *mcp.CallToolResult) string { return r.Content[0].(*mcp.TextContent).Text }

	record := map[string]any{"patient_id": "p1", "fact_type": "FACT_SYMPTOM", "raw_name": "dizzy since Monday", "assertion": "present",
		"tags": []string{"FACT_SYMPTOM", "SYMPTOM_DIZZINESS"}, "confidence": 0.8, "date": "2026-10-12",
		"links": []map[string]any{{"target_fact_id": "m1", "relationship": "adverse_effect_of"}}}

	res := call([]string{"read"}, "record_fact", record)
	if !res.IsError || !strings.Contains(text(res), CodeForbidden) {
		t.Errorf("read-only credential wrote: %s", text(res))
	}

	res = call([]string{"read", "write"}, "record_fact", record)
	if res.IsError || !strings.Contains(text(res), `"fact_id":"f-new"`) {
		t.Fatalf("record_fact = %s", text(res))
	}
	if writer.actor.Origin != ingest.OriginAgent || writer.actor.ID != "stdio" {
		t.Errorf("actor = %+v", writer.actor)
	}
	f := writer.facts[0]
	if f.Data["date"] != "2026-10-12" || len(f.Links) != 1 || f.Links[0].Target != "m1" {
		t.Errorf("fact = %+v", f)
	}

	res = call([]string{"write", "clinician"}, "link_facts", map[string]any{"patient_id": "p1",
		"source_fact_id": "m1", "target_fact_id": "c1", "link_type": "indicated_for"})
	if res.IsError || writer.actor.Origin != ingest.OriginClinician {
		t.Errorf("link_facts = %s actor %+v", text(res), writer.actor)
	}

	// correct_fact passes only the fields given; the write service keeps the rest
	// of the original and requires a reason (covered by the integration test)
	res = call([]string{"write"}, "correct_fact", map[string]any{"patient_id": "p1", "fact_id": "m1",
		"reason": "dose misread", "data": map[string]any{"drug_name_raw": "Metformin", "dose_value": 1000}})
	if res.IsError {
		t.Fatalf("correct_fact = %s", text(res))
	}
	if writer.replace.RawName != "" || writer.replace.Data["dose_value"] != float64(1000) || writer.replace.Tags != nil {
		t.Errorf("replacement = %+v", writer.replace)
	}

	// Validation errors map to INVALID_TAG with suggestions
	writer.err = &ingest.ValidationError{Problems: []string{"unknown tags: SYMPTOM_DIZZY"}, UnknownTags: []string{"SYMPTOM_DIZZY"},
		Suggestions: map[string][]string{"SYMPTOM_DIZZY": {"SYMPTOM_DIZZINESS"}}}
	res = call([]string{"write"}, "record_fact", record)
	if !res.IsError || !strings.Contains(text(res), CodeInvalidTag) || !strings.Contains(text(res), "SYMPTOM_DIZZINESS") {
		t.Errorf("validation error = %s", text(res))
	}
	writer.err = ingest.ErrNotFound
	res = call([]string{"write"}, "retract_link", map[string]any{"patient_id": "p1", "link_id": "x", "reason": "wrong"})
	if !strings.Contains(text(res), CodeLinkNotFound) {
		t.Errorf("retract missing link = %s", text(res))
	}
}

func TestWriteToolsHiddenWithoutWriter(t *testing.T) {
	ctx := context.Background()
	server := NewServer(newTools(t, &fakeFacts{}), FixedSession("t1", []string{"read", "write"}), &fakeAuthz{}, "test")
	sT, cT := mcp.NewInMemoryTransports()
	if _, err := server.Connect(ctx, sT, nil); err != nil {
		t.Fatal(err)
	}
	session, _ := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "0"}, nil).Connect(ctx, cT, nil)
	defer session.Close()
	list, _ := session.ListTools(ctx, nil)
	for _, tool := range list.Tools {
		if tool.Name == "record_fact" {
			t.Error("write tools registered without a writer")
		}
	}
}

type fakeKeyAuth struct{}

func (fakeKeyAuth) Authenticate(_ context.Context, key string) (*tenant.Principal, error) {
	if key == "nmr_good" {
		return &tenant.Principal{TenantID: "t1", KeyID: "k9", Scopes: []string{"read", "write"}}, nil
	}
	return nil, tenant.ErrNotFound
}

// TestHTTPTransportWithAPIKey runs the real Streamable HTTP handler behind the bearer middleware
func TestHTTPTransportWithAPIKey(t *testing.T) {
	ctx := context.Background()
	writer := &fakeWriter{}
	tools := newTools(t, graphFacts()).WithWriter(writer)
	verifier, err := NewTokenVerifier(nil, fakeKeyAuth{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	server := NewServer(tools, TokenSession(), &fakeAuthz{}, "test")
	handler := auth.RequireBearerToken(verifier, nil)(HTTPHandler(server))
	srv := httptest.NewServer(handler)
	defer srv.Close()

	connect := func(key string) (*mcp.ClientSession, error) {
		client := mcp.NewClient(&mcp.Implementation{Name: "http-test", Version: "0"}, nil)
		transport := &mcp.StreamableClientTransport{Endpoint: srv.URL, HTTPClient: &http.Client{Transport: bearerTransport{key}}}
		return client.Connect(ctx, transport, nil)
	}
	if _, err := connect("nmr_bad"); err == nil {
		t.Error("bad key connected")
	}
	session, err := connect("nmr_good")
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer session.Close()
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "link_facts", Arguments: map[string]any{
		"patient_id": "p1", "source_fact_id": "m1", "target_fact_id": "c1", "link_type": "indicated_for"}})
	if err != nil || res.IsError {
		t.Fatalf("link_facts over HTTP = %+v, %v", res, err)
	}
	if writer.actor.ID != "key:k9" || writer.actor.Origin != ingest.OriginAgent {
		t.Errorf("actor = %+v", writer.actor)
	}
}

// TestHTTPAnyInstanceAnswers connects through one instance and calls a tool
// on another, as behind a load balancer or Cloud Run with two instances
func TestHTTPAnyInstanceAnswers(t *testing.T) {
	ctx := context.Background()
	tools := newTools(t, graphFacts()).WithWriter(&fakeWriter{})
	verifier, err := NewTokenVerifier(nil, fakeKeyAuth{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var instances []*httptest.Server
	for range 2 {
		server := NewServer(tools, TokenSession(), &fakeAuthz{}, "test")
		srv := httptest.NewServer(auth.RequireBearerToken(verifier, nil)(HTTPHandler(server)))
		defer srv.Close()
		instances = append(instances, srv)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "http-test", Version: "0"}, nil)
	rr := &roundRobin{key: "nmr_good", instances: instances}
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: instances[0].URL, HTTPClient: &http.Client{Transport: rr}}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer session.Close()
	for i := range 3 {
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_tags", Arguments: map[string]any{"axis": "fact"}})
		if err != nil || res.IsError {
			t.Fatalf("call %d = %+v, %v", i, res, err)
		}
	}
	if rr.sent[0] == 0 || rr.sent[1] == 0 {
		t.Errorf("requests per instance = %v, want both used", rr.sent)
	}
}

// roundRobin sends each request to the next instance, with a bearer key
type roundRobin struct {
	key       string
	instances []*httptest.Server
	next      int
	sent      [2]int
}

func (r *roundRobin) RoundTrip(req *http.Request) (*http.Response, error) {
	i := r.next % len(r.instances)
	r.next++
	r.sent[i]++
	req = req.Clone(req.Context())
	req.URL.Host = strings.TrimPrefix(r.instances[i].URL, "http://")
	req.Host = req.URL.Host
	req.Header.Set("Authorization", "Bearer "+r.key)
	return http.DefaultTransport.RoundTrip(req)
}

type bearerTransport struct{ key string }

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.key)
	return http.DefaultTransport.RoundTrip(r)
}
