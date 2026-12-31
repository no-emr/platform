package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/no-emr/platform/internal/mcp"
	"github.com/no-emr/platform/internal/tenant"
	"github.com/no-emr/platform/internal/webhook"
	"github.com/no-emr/platform/pkg/models"
)

type fakeRecords struct {
	facts   mcp.GetFactsInput
	related mcp.GetRelatedFactsInput
	tenant  string
	err     *mcp.ToolError
}

func (f *fakeRecords) GetFacts(_ context.Context, tenantID string, in mcp.GetFactsInput) (*mcp.GetFactsOutput, *mcp.ToolError) {
	f.tenant, f.facts = tenantID, in
	if f.err != nil {
		return nil, f.err
	}
	return &mcp.GetFactsOutput{Facts: []mcp.FactView{{FactID: "f1"}}, TotalCount: 1}, nil
}
func (f *fakeRecords) GetRelatedFacts(_ context.Context, _ string, in mcp.GetRelatedFactsInput) (*mcp.GetRelatedFactsOutput, *mcp.ToolError) {
	f.related = in
	return &mcp.GetRelatedFactsOutput{Root: in.FactID}, nil
}
func (f *fakeRecords) GetTimeline(context.Context, string, mcp.GetTimelineInput) (*mcp.GetTimelineOutput, *mcp.ToolError) {
	return &mcp.GetTimelineOutput{}, nil
}
func (f *fakeRecords) GetPatientSummary(context.Context, string, mcp.GetPatientSummaryInput) (*mcp.GetPatientSummaryOutput, *mcp.ToolError) {
	return &mcp.GetPatientSummaryOutput{AllergyStatus: mcp.AllergyNotRecorded}, nil
}
func (f *fakeRecords) ListTags(in mcp.ListTagsInput) (*mcp.ListTagsOutput, *mcp.ToolError) {
	return &mcp.ListTagsOutput{Tags: []mcp.TagView{{TagID: in.Search}}, TotalCount: 1}, nil
}

func TestReadRecord(t *testing.T) {
	e := newEnv(t)
	records := &fakeRecords{}
	e.server.deps.Records = records
	base := "/v1/patients/" + patientID

	w := e.do("GET", base+"/facts?fact_types=FACT_LAB,FACT_VITAL&tags_any=ORGAN_RENAL&tags_any=ORGAN_CARDIOVASCULAR&min_confidence=0.5&include_historical=false&include_links=true&limit=5", "read-key", "", nil)
	in := records.facts
	if w.Code != 200 || records.tenant != "t1" || in.PatientID != patientID || len(in.FactTypes) != 2 || len(in.TagsAny) != 2 ||
		in.MinConfidence != 0.5 || in.IncludeHistorical == nil || *in.IncludeHistorical || !in.IncludeLinks || in.Limit != 5 {
		t.Errorf("facts = %d %s; input %+v", w.Code, w.Body, in)
	}
	fact := "33333333-3333-3333-3333-333333333333"
	if w := e.do("GET", base+"/facts/"+fact+"/related?depth=2", "read-key", "", nil); w.Code != 200 || records.related.FactID != fact || records.related.Depth != 2 {
		t.Errorf("related = %d %+v", w.Code, records.related)
	}
	for _, path := range []string{"/timeline?group_by=month", "/summary?sections=allergies"} {
		if w := e.do("GET", base+path, "read-key", "", nil); w.Code != 200 {
			t.Errorf("%s = %d %s", path, w.Code, w.Body)
		}
	}

	for name, c := range map[string]struct {
		path, key string
		code      int
	}{
		"ingest key":        {base + "/facts", "ingest-key", 403},
		"no key":            {base + "/facts", "", 401},
		"unknown parameter": {base + "/facts?fact_type=FACT_LAB", "read-key", 400},
		"bad number":        {base + "/facts?limit=ten", "read-key", 400},
		"bad flag":          {base + "/facts?include_negated=maybe", "read-key", 400},
		"repeated value":    {base + "/facts?limit=1&limit=2", "read-key", 400},
		"bad patient ID":    {"/v1/patients/x/summary", "read-key", 404},
		"bad fact ID":       {base + "/facts/x/related", "read-key", 404},
	} {
		if w := e.do("GET", c.path, c.key, "", nil); w.Code != c.code {
			t.Errorf("%s = %d %s, want %d", name, w.Code, w.Body, c.code)
		}
	}
	for code, want := range map[string]int{mcp.CodePatientNotFound: 404, mcp.CodeInvalidTag: 400, mcp.CodeDatabaseError: 500} {
		records.err = &mcp.ToolError{Code: code, Message: "m"}
		if w := e.do("GET", base+"/facts", "read-key", "", nil); w.Code != want {
			t.Errorf("%s = %d, want %d", code, w.Code, want)
		}
	}
}

type fakeLimiter struct{ err error }

func (f *fakeLimiter) Allow(context.Context, string) error { return f.err }

func TestRateLimited(t *testing.T) {
	e := newEnv(t)
	limiter := &fakeLimiter{}
	e.server.deps.Limiter = limiter
	if w := e.do("GET", "/v1/organization", "read-key", "", nil); w.Code != 200 {
		t.Errorf("under the limit = %d", w.Code)
	}
	limiter.err = &tenant.LimitError{Period: "hour", RetryAfter: 90*time.Second + time.Millisecond}
	w := e.do("GET", "/v1/organization", "read-key", "", nil)
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != "91" || !strings.Contains(w.Body.String(), "RATE_LIMITED") {
		t.Errorf("over the limit = %d %v %s", w.Code, w.Header(), w.Body)
	}
	if w := e.do("GET", "/v1/admin/tenants/t1", adminToken, "", nil); w.Code != 200 {
		t.Errorf("operator routes are not limited: %d", w.Code)
	}
}

func TestAdmin_RateLimitDefaults(t *testing.T) {
	e := newEnv(t)
	e.tenants.stored["t1"].RateLimitPerHour, e.tenants.stored["t1"].RateLimitPerDay = 7, 70
	e.do("PUT", "/v1/admin/tenants/t1", adminToken, "application/json", []byte(`{"name":"Clinic","rate_limit_per_day":0}`))
	if u := e.tenants.updated; u.RateLimitPerHour != 7 || u.RateLimitPerDay != 0 {
		t.Errorf("update: omitted limit must be kept and 0 stored: %+v", u)
	}
	e.do("POST", "/v1/admin/tenants", adminToken, "application/json", []byte(`{"name":"New"}`))
	if n := e.tenants.stored["t-new"]; n.RateLimitPerHour != models.DefaultRateLimitPerHour || n.RateLimitPerDay != models.DefaultRateLimitPerDay {
		t.Errorf("create without limits = %+v", n)
	}
}

func TestAdmin_DeleteTenant(t *testing.T) {
	e := newEnv(t)
	if w := e.do("DELETE", "/v1/admin/tenants/t1", adminToken, "", nil); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "TENANT_ACTIVE") {
		t.Errorf("active tenant = %d %s", w.Code, w.Body)
	}
	e.tenants.stored["t1"].Status = models.TenantStatusSuspended
	if w := e.do("DELETE", "/v1/admin/tenants/t1", "ingest-key", "", nil); w.Code != http.StatusUnauthorized {
		t.Errorf("tenant key = %d", w.Code)
	}
	if w := e.do("DELETE", "/v1/admin/tenants/t1", adminToken, "", nil); w.Code != http.StatusNoContent {
		t.Errorf("suspended tenant = %d", w.Code)
	}
	if w := e.do("DELETE", "/v1/admin/tenants/t1", adminToken, "", nil); w.Code != http.StatusNotFound {
		t.Errorf("deleted tenant = %d", w.Code)
	}
}

type fakeWebhooks struct{ err error }

func (f *fakeWebhooks) Create(_ context.Context, _, url, _ string, _ []string) (*webhook.Webhook, string, error) {
	return &webhook.Webhook{ID: "w1", URL: url}, "whsec_x", f.err
}
func (f *fakeWebhooks) List(context.Context, string) ([]webhook.Webhook, error) {
	return []webhook.Webhook{{ID: "w1"}}, nil
}
func (f *fakeWebhooks) Delete(context.Context, string, string) error { return f.err }

func TestAdmin_Webhooks(t *testing.T) {
	e := newEnv(t)
	hooks := &fakeWebhooks{}
	e.server.deps.Webhooks = hooks
	id := "44444444-4444-4444-4444-444444444444"
	e.tenants.stored[id] = &models.Tenant{ID: id, Status: models.TenantStatusActive}
	base := "/v1/admin/tenants/" + id + "/webhooks"
	body := []byte(`{"url":"https://example.org/hook"}`)

	if w := e.do("POST", base, "read-key", "application/json", body); w.Code != 401 {
		t.Errorf("tenant key = %d", w.Code)
	}
	if w := e.do("POST", base, adminToken, "application/json", body); w.Code != 201 || !strings.Contains(w.Body.String(), `"secret":"whsec_x"`) {
		t.Errorf("create = %d %s", w.Code, w.Body)
	}
	if w := e.do("GET", base, adminToken, "", nil); w.Code != 200 || strings.Contains(w.Body.String(), "whsec_") {
		t.Errorf("list = %d %s", w.Code, w.Body)
	}
	if w := e.do("GET", "/v1/admin/tenants/55555555-5555-5555-5555-555555555555/webhooks", adminToken, "", nil); w.Code != 404 {
		t.Errorf("missing tenant = %d", w.Code)
	}
	hooks.err = &webhook.ValidationError{Message: "url must use https"}
	if w := e.do("POST", base, adminToken, "application/json", body); w.Code != 400 {
		t.Errorf("invalid = %d", w.Code)
	}
	hooks.err = webhook.ErrNotFound
	if w := e.do("DELETE", base+"/w9", adminToken, "", nil); w.Code != 404 {
		t.Errorf("delete missing = %d", w.Code)
	}
}
