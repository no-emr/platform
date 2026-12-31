package api

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/internal/tenant"
	"github.com/no-emr/platform/pkg/bus"
	"github.com/no-emr/platform/pkg/logger"
	"github.com/no-emr/platform/pkg/models"
)

const adminToken = "operator-secret"

type fakeTenants struct {
	stored  map[string]*models.Tenant
	updated *models.Tenant
}

func (f *fakeTenants) Onboard(_ context.Context, t *models.Tenant, label string, scopes []string) (*tenant.Onboarded, error) {
	if t.Name == "" {
		return nil, &tenant.ValidationError{Message: "name is required"}
	}
	t.ID = "t-new"
	f.stored[t.ID] = t
	return &tenant.Onboarded{Tenant: t, APIKey: "nmr_plain", Key: &tenant.APIKey{ID: "k1", Label: label, Scopes: scopes}}, nil
}
func (f *fakeTenants) Update(_ context.Context, t *models.Tenant) (*models.Tenant, error) {
	f.updated = t
	return t, nil
}
func (f *fakeTenants) Get(_ context.Context, id string) (*models.Tenant, error) {
	if t, ok := f.stored[id]; ok {
		return t, nil
	}
	return nil, tenant.ErrNotFound
}
func (f *fakeTenants) List(context.Context, int, int) ([]*models.Tenant, error) { return nil, nil }
func (f *fakeTenants) CreateAPIKey(context.Context, string, string, []string) (string, *tenant.APIKey, error) {
	return "nmr_k2", &tenant.APIKey{ID: "k2"}, nil
}
func (f *fakeTenants) ListAPIKeys(context.Context, string) ([]tenant.APIKey, error) { return nil, nil }
func (f *fakeTenants) RevokeAPIKey(context.Context, string, string) error           { return nil }
func (f *fakeTenants) RotateKey(_ context.Context, id string) (int, error) {
	if _, ok := f.stored[id]; !ok {
		return 0, tenant.ErrNotFound
	}
	return 2, nil
}

func (f *fakeTenants) Delete(_ context.Context, id string) error {
	t, ok := f.stored[id]
	if !ok {
		return tenant.ErrNotFound
	}
	if t.Status == models.TenantStatusActive {
		return tenant.ErrActive
	}
	delete(f.stored, id)
	return nil
}

// fakeArtifacts stands in for the encrypted artifact store
type fakeArtifacts map[string][]byte

func (f fakeArtifacts) Put(_ context.Context, tenantID, sourceID string, data []byte, _ string) (string, error) {
	f[tenantID+"/"+sourceID] = data
	return "mem://" + tenantID + "/" + sourceID, nil
}
func (f fakeArtifacts) Get(_ context.Context, tenantID, sourceID string) ([]byte, error) {
	return f[tenantID+"/"+sourceID], nil
}

type fakeKeys struct{}

func (fakeKeys) Authenticate(_ context.Context, key string) (*tenant.Principal, error) {
	switch key {
	case "ingest-key":
		return &tenant.Principal{TenantID: "t1", KeyID: "k1", Scopes: []string{"ingest"}}, nil
	case "read-key":
		return &tenant.Principal{TenantID: "t1", KeyID: "k3", Scopes: []string{"read"}}, nil
	case "write-key":
		return &tenant.Principal{TenantID: "t1", KeyID: "k4", Scopes: []string{"write"}}, nil
	}
	if scope, ok := strings.CutPrefix(key, "only-"); ok {
		return &tenant.Principal{TenantID: "t1", KeyID: "k-" + scope, Scopes: []string{scope}}, nil
	}
	return nil, tenant.ErrNotFound
}

const patientID = "11111111-1111-1111-1111-111111111111"

type fakePatients struct{ added []string }

func (f *fakePatients) ResolveByIdentifier(_ context.Context, _, kind, value string) (string, bool, error) {
	return patientID, true, nil
}
func (f *fakePatients) AddIdentifier(_ context.Context, _, _, kind, value string) error {
	if value == "taken" {
		return clinical.ErrIdentifierOwned
	}
	f.added = append(f.added, kind)
	return nil
}
func (f *fakePatients) SetDemographics(context.Context, string, string, string, string) error {
	return nil
}
func (f *fakePatients) Exists(_ context.Context, _, id string) (bool, error) {
	return id == patientID, nil
}
func (f *fakePatients) List(context.Context, string, int, int) ([]clinical.PatientInfo, int, error) {
	return []clinical.PatientInfo{{PatientID: patientID}}, 1, nil
}

type fakeSources struct{ created []ingest.Source }

func (f *fakeSources) CreateSource(_ context.Context, src ingest.Source) (string, error) {
	f.created = append(f.created, src)
	return src.ID, nil
}
func (f *fakeSources) GetSource(_ context.Context, _, id string) (*ingest.Source, error) {
	for _, s := range f.created {
		if s.ID == id {
			s.ProcessingStatus = ingest.StatusCompleted
			return &s, nil
		}
	}
	return nil, ingest.ErrNotFound
}
func (f *fakeSources) FindByChannelMessage(_ context.Context, _ string, _ models.ChannelType, msgID string) (*ingest.Source, error) {
	for _, s := range f.created {
		if s.ChannelMessageID == msgID {
			return &s, nil
		}
	}
	return nil, nil
}
func (f *fakeSources) LatestExtraction(context.Context, string, string) (*ingest.ExtractionSummary, error) {
	return &ingest.ExtractionSummary{Status: "completed", FactsStored: 1}, nil
}
func (f *fakeSources) ListSources(_ context.Context, _, patient string, _, _ int) ([]ingest.DocumentInfo, int, error) {
	out := []ingest.DocumentInfo{}
	for _, s := range f.created {
		if s.PatientID == patient {
			out = append(out, ingest.DocumentInfo{SourceID: s.ID, HasOriginal: ingest.HasOriginal(s.StorageURI)})
		}
	}
	return out, len(out), nil
}

type fakeFacts struct{ q clinical.FactQuery }

func (f *fakeFacts) QueryFacts(_ context.Context, q clinical.FactQuery) ([]clinical.StoredFact, int, error) {
	f.q = q
	return []clinical.StoredFact{{FactID: "f1", FactType: "FACT_LAB"}}, 1, nil
}

type fakeWriter struct {
	actor   ingest.Actor
	replace clinical.Fact
	reason  string
	err     error
}

func (w *fakeWriter) CorrectFact(_ context.Context, _, _ string, actor ingest.Actor, _ string, r clinical.Fact, reason string) (*ingest.RecordResult, error) {
	w.actor, w.replace, w.reason = actor, r, reason
	if w.err != nil {
		return nil, w.err
	}
	return &ingest.RecordResult{SourceID: "s", FactIDs: []string{"f2"}}, nil
}
func (w *fakeWriter) LinkFacts(_ context.Context, _, _ string, actor ingest.Actor, _, _, _, _ string, _ float64) (string, error) {
	w.actor = actor
	return "l1", w.err
}
func (w *fakeWriter) RetractLink(_ context.Context, _, _ string, actor ingest.Actor, _, reason string) error {
	w.actor, w.reason = actor, reason
	return w.err
}

func (w *fakeWriter) ReviewFact(_ context.Context, _, _ string, actor ingest.Actor, factID, decision string) (*ingest.Review, error) {
	return &ingest.Review{FactID: factID, Decision: decision, ReviewedBy: actor.ID}, nil
}

func (w *fakeWriter) Reviews(context.Context, string, string, string) ([]ingest.Review, error) {
	return []ingest.Review{}, nil
}

func (w *fakeWriter) RecordFacts(_ context.Context, _, _ string, actor ingest.Actor, _, _, _ string, facts []clinical.Fact) (*ingest.RecordResult, error) {
	w.actor = actor
	if w.err != nil {
		return nil, w.err
	}
	return &ingest.RecordResult{SourceID: "s", FactIDs: []string{"f1"}}, nil
}

type fakeProducer struct{ msgs [][]byte }

func (p *fakeProducer) Publish(_ context.Context, _ string, _, value []byte) error {
	p.msgs = append(p.msgs, value)
	return nil
}
func (p *fakeProducer) PublishBatch(context.Context, string, []bus.Message) error { return nil }
func (p *fakeProducer) Close() error                                              { return nil }

type env struct {
	server   *Server
	tenants  *fakeTenants
	sources  *fakeSources
	producer *fakeProducer
	writer   *fakeWriter
	facts    *fakeFacts
	store    fakeArtifacts
	patients *fakePatients
	access   *fakeAccess
}

func newEnv(t *testing.T) *env {
	t.Helper()
	gin.SetMode(gin.TestMode)
	if err := logger.Initialize("production"); err != nil {
		t.Fatal(err)
	}
	store := fakeArtifacts{}
	e := &env{
		tenants: &fakeTenants{stored: map[string]*models.Tenant{"t1": {ID: "t1", Name: "Clinic", OrgType: models.OrgClinic, Status: models.TenantStatusActive}}},
		sources: &fakeSources{}, producer: &fakeProducer{}, writer: &fakeWriter{}, facts: &fakeFacts{}, store: store,
		patients: &fakePatients{}, access: &fakeAccess{},
	}
	e.server = NewServer(Deps{Tenants: e.tenants, Keys: fakeKeys{}, Access: e.access, Patients: e.patients, Sources: e.sources,
		Facts: e.facts, Writer: e.writer, Artifacts: store, Producer: e.producer,
		AdminTokens: []string{tenant.HashKey(adminToken)}, MaxUploadBytes: 1024})
	return e
}

func (e *env) do(method, path, token, contentType string, body []byte, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	e.server.Handler().ServeHTTP(w, req)
	return w
}

func TestAdmin_AuthAndOnboard(t *testing.T) {
	e := newEnv(t)
	body := []byte(`{"name":"Downtown Clinic","org_type":"pharmacy","api_key":{"label":"integration","scopes":["ingest","read","write"]}}`)

	if w := e.do("POST", "/v1/admin/tenants", "", "application/json", body); w.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", w.Code)
	}
	if w := e.do("POST", "/v1/admin/tenants", "ingest-key", "application/json", body); w.Code != http.StatusUnauthorized {
		t.Errorf("tenant key on admin = %d", w.Code)
	}
	w := e.do("POST", "/v1/admin/tenants", adminToken, "application/json", body)
	if w.Code != http.StatusCreated {
		t.Fatalf("onboard = %d %s", w.Code, w.Body)
	}
	var resp struct {
		Tenant TenantView `json:"tenant"`
		APIKey string     `json:"api_key"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.APIKey != "nmr_plain" || resp.Tenant.OrgType != "pharmacy" || resp.Tenant.Name != "Downtown Clinic" {
		t.Errorf("response = %+v", resp)
	}

	bad := e.do("POST", "/v1/admin/tenants", adminToken, "application/json", []byte(`{"name":"x","api_key":{"scopes":["root"]}}`))
	if bad.Code != http.StatusBadRequest {
		t.Errorf("bad scope = %d", bad.Code)
	}
}

func TestAdmin_Update(t *testing.T) {
	e := newEnv(t)
	w := e.do("PUT", "/v1/admin/tenants/t1", adminToken, "application/json", []byte(`{"name":"Renamed","rate_limit_per_day":100}`))
	if w.Code != http.StatusOK || e.tenants.updated.Name != "Renamed" || e.tenants.updated.RateLimitPerDay != 100 {
		t.Fatalf("update = %d %s", w.Code, w.Body)
	}
	if w := e.do("GET", "/v1/admin/tenants/missing", adminToken, "", nil); w.Code != http.StatusNotFound {
		t.Errorf("missing tenant = %d", w.Code)
	}
}

func TestOrganization(t *testing.T) {
	e := newEnv(t)
	for _, key := range []string{"ingest-key", "read-key"} {
		w := e.do("GET", "/v1/organization", key, "", nil)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"tenant_id":"t1"`) || !strings.Contains(w.Body.String(), `"org_type":"clinic"`) {
			t.Errorf("%s: organization = %d %s", key, w.Code, w.Body)
		}
	}
	if w := e.do("GET", "/v1/organization", "bogus", "", nil); w.Code != http.StatusUnauthorized {
		t.Errorf("bad key = %d", w.Code)
	}
}

func TestPatients(t *testing.T) {
	e := newEnv(t)
	w := e.do("POST", "/v1/patients", "ingest-key", "application/json",
		[]byte(`{"identifiers":[{"kind":"phone","value":"+1 555 0100"},{"kind":"mrn","value":"MRN-9"}],"date_of_birth":"1961-04-02","sex":"female"}`))
	if w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), patientID) || len(e.patients.added) != 1 {
		t.Errorf("upsert = %d %s", w.Code, w.Body)
	}
	if w := e.do("POST", "/v1/patients", "read-key", "application/json", []byte(`{"identifiers":[{"kind":"phone","value":"1"}]}`)); w.Code != http.StatusForbidden {
		t.Errorf("read-only key = %d", w.Code)
	}
	if w := e.do("POST", "/v1/patients", "ingest-key", "application/json", []byte(`{"identifiers":[{"kind":"phone","value":"+15555550100"},{"kind":"mrn","value":"taken"}]}`)); w.Code != http.StatusConflict {
		t.Errorf("owned identifier = %d", w.Code)
	}
	if w := e.do("POST", "/v1/patients", "ingest-key", "application/json", []byte(`{"identifiers":[{"kind":"phone","value":"0412 345"}]}`)); w.Code != http.StatusBadRequest {
		t.Errorf("non-E.164 phone = %d", w.Code)
	}
	if w := e.do("POST", "/v1/patients", "ingest-key", "application/json", []byte(`{"identifiers":[]}`)); w.Code != http.StatusBadRequest {
		t.Errorf("no identifiers = %d", w.Code)
	}
	if w := e.do("POST", "/v1/patients", "bogus", "application/json", nil); w.Code != http.StatusUnauthorized {
		t.Errorf("bad key = %d", w.Code)
	}
}

func TestUploadDocument_RawAndMultipartAndIdempotency(t *testing.T) {
	e := newEnv(t)
	png := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, make([]byte, 32)...)

	w := e.do("POST", "/v1/patients/"+patientID+"/documents?document_type=lab_pdf&note=fasting&client_ref=conv:1:2", "ingest-key", "", png,
		"Idempotency-Key", "upload-1")
	if w.Code != http.StatusAccepted {
		t.Fatalf("raw upload = %d %s", w.Code, w.Body)
	}
	if len(e.sources.created) != 1 || e.sources.created[0].MimeType != "image/png" || e.sources.created[0].PatientID != patientID {
		t.Errorf("source = %+v", e.sources.created)
	}
	job, err := models.DocumentJobFromJSON(e.producer.msgs[0])
	if err != nil || job.DocumentType != "lab_pdf" || job.Note != "fasting" || job.PatientID != patientID || job.TenantID != "t1" ||
		job.SourceID != e.sources.created[0].ID || job.MimeType != "image/png" || job.ClientRef != "conv:1:2" {
		t.Errorf("document job = %+v %v", job, err)
	}
	if data := e.store["t1/"+e.sources.created[0].ID]; len(data) != len(png) {
		t.Errorf("stored bytes = %d (artifacts are stored per tenant)", len(data))
	}

	// A retry while the source is still pending queues it again with the stored client_ref
	again := e.do("POST", "/v1/patients/"+patientID+"/documents", "ingest-key", "", png, "Idempotency-Key", "upload-1")
	if again.Code != http.StatusOK || !strings.Contains(again.Body.String(), `"duplicate":true`) || len(e.sources.created) != 1 || len(e.producer.msgs) != 2 {
		t.Errorf("idempotent retry = %d %s", again.Code, again.Body)
	}
	if job, _ := models.DocumentJobFromJSON(e.producer.msgs[1]); job == nil || job.ClientRef != "conv:1:2" || job.DocumentType != "lab_pdf" {
		t.Errorf("requeued job = %+v", job)
	}
	if w := e.do("POST", "/v1/patients/"+patientID+"/documents?client_ref="+strings.Repeat("x", 201), "ingest-key", "", png); w.Code != 400 {
		t.Errorf("long client_ref = %d", w.Code)
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, _ := mw.CreateFormFile("file", "rx.pdf")
	if _, err := part.Write([]byte("%PDF-1.4 test")); err != nil {
		t.Fatal(err)
	}
	if err := mw.WriteField("document_type", "prescription_image"); err != nil {
		t.Fatal(err)
	}
	mw.Close()
	w = e.do("POST", "/v1/patients/"+patientID+"/documents", "ingest-key", mw.FormDataContentType(), buf.Bytes())
	if w.Code != http.StatusAccepted || e.sources.created[1].MimeType != "application/pdf" {
		t.Errorf("multipart upload = %d %s %+v", w.Code, w.Body, e.sources.created)
	}

	cases := []struct {
		name, path, ct string
		body           []byte
		code           int
	}{
		{"unknown patient", "/v1/patients/22222222-2222-2222-2222-222222222222/documents", "image/png", png, 404},
		{"empty", "/v1/patients/" + patientID + "/documents", "image/png", nil, 400},
		{"too large", "/v1/patients/" + patientID + "/documents", "image/png", make([]byte, 2048), 400},
		{"unsupported type", "/v1/patients/" + patientID + "/documents", "application/zip", []byte("PK..."), 400},
		{"bad hint", "/v1/patients/" + patientID + "/documents?document_type=x", "image/png", png, 400},
	}
	for _, c := range cases {
		if w := e.do("POST", c.path, "ingest-key", c.ct, c.body); w.Code != c.code {
			t.Errorf("%s = %d %s", c.name, w.Code, w.Body)
		}
	}

	doc := e.do("GET", "/v1/patients/"+patientID+"/documents/"+e.sources.created[0].ID, "ingest-key", "", nil)
	if doc.Code != 200 || !strings.Contains(doc.Body.String(), `"facts_total":1`) || e.facts.q.SourceID != e.sources.created[0].ID ||
		!strings.Contains(doc.Body.String(), `"client_ref":"conv:1:2"`) || !strings.Contains(doc.Body.String(), `"summary":"I read`) {
		t.Errorf("get document = %d %s", doc.Code, doc.Body)
	}
	if w := e.do("GET", "/v1/patients/"+patientID+"/documents/33333333-3333-3333-3333-333333333333", "ingest-key", "", nil); w.Code != 404 {
		t.Errorf("missing document = %d", w.Code)
	}
}

func TestRecordFacts(t *testing.T) {
	e := newEnv(t)
	body := []byte(`{"facts":[{"id":"acn_lab_001","fact_type":"FACT_LAB","raw_name":"HbA1c 7.9","tags":["FACT_LAB"],"confidence":1}]}`)
	w := e.do("POST", "/v1/patients/"+patientID+"/facts", "ingest-key", "application/json", body)
	if w.Code != http.StatusCreated || e.writer.actor.Origin != ingest.OriginAPI || e.writer.actor.ID != "key:k1" {
		t.Errorf("record = %d %s actor %+v", w.Code, w.Body, e.writer.actor)
	}
	e.writer.err = &ingest.ValidationError{Problems: []string{"unknown tags: LAB_X"}, UnknownTags: []string{"LAB_X"}}
	w = e.do("POST", "/v1/patients/"+patientID+"/facts", "ingest-key", "application/json", body)
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "LAB_X") {
		t.Errorf("invalid facts = %d %s", w.Code, w.Body)
	}
}

func TestAdmin_TenantKeys(t *testing.T) {
	e := newEnv(t)
	if w := e.do("POST", "/v1/admin/tenants/t1/keys/rotate", adminToken, "", nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"data_key_version":2`) {
		t.Errorf("rotate = %d %s", w.Code, w.Body)
	}
	if w := e.do("POST", "/v1/admin/tenants/missing/keys/rotate", adminToken, "", nil); w.Code != http.StatusNotFound {
		t.Errorf("rotate missing tenant = %d", w.Code)
	}
	if w := e.do("POST", "/v1/admin/tenants/t1/keys/rotate", "ingest-key", "", nil); w.Code != http.StatusUnauthorized {
		t.Errorf("rotate with tenant key = %d", w.Code)
	}
}
