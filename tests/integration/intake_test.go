//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/no-emr/platform/internal/inbox"
	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/internal/processor"
	"github.com/no-emr/platform/pkg/ai"
	"github.com/no-emr/platform/pkg/events"
	"github.com/no-emr/platform/pkg/models"
)

// namedProvider answers every extraction with one allergy from a document
// that names patient
type namedProvider struct{ patient string }

func (p *namedProvider) Generate(_ context.Context, req *ai.GenerateRequest) (*ai.GenerateResponse, error) {
	text := "clinical_note"
	if req.JSONOutput {
		text = `{"source_type":"clinical_note","document_patient_name":"` + p.patient + `","facts":[
			{"id":"acn_alg_001","fact_type":"FACT_ALLERGY","raw_name":"Allergic to latex","assertion":"present","status":"active",
			 "data":{"allergen":"latex"},"tags":["FACT_ALLERGY"],"confidence":0.9}]}`
	}
	return &ai.GenerateResponse{Text: text, Model: "stub", Provider: "stub"}, nil
}
func (p *namedProvider) Name() string                      { return "stub" }
func (p *namedProvider) HealthCheck(context.Context) error { return nil }

func TestInboxAndWrongPerson(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	p := newPeople(t, e)
	alice, carol := p.token("in-alice"), p.token("in-carol")
	patientID := p.json(alice, "POST", "/v1/patients", `{"role":"owner"}`)["patient_id"].(string)
	base := "/v1/patients/" + patientID
	tenantID := tenantOf(t, e, patientID)

	// The record's name is stored sealed
	if w := p.do(alice, "PUT", base+"/name", "application/json", []byte(`{"name":"Asha Rao"}`)); w.Code != http.StatusNoContent {
		t.Fatalf("set name = %d %s", w.Code, w.Body)
	}
	var plain int
	e.db.QueryRow(ctx, `SELECT COUNT(*) FROM patient WHERE id::text = $1 AND position('Asha' in convert_from(name_enc, 'LATIN1')) > 0`, patientID).Scan(&plain)
	if plain != 0 {
		t.Error("the name is stored readable")
	}

	key, _, err := p.tenants.CreateAPIKey(ctx, tenantID, "forwarder", []string{"ingest"})
	if err != nil {
		t.Fatal(err)
	}
	upload := func(token, sender string) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("file", "note.txt")
		fw.Write([]byte("synthetic clinic note"))
		if sender != "" {
			mw.WriteField("sender", sender)
		}
		mw.Close()
		return p.do(token, "POST", base+"/documents", mw.FormDataContentType(), buf.Bytes())
	}
	senderOf := func(sourceID string) string {
		var s string
		e.db.QueryRow(ctx, `SELECT sender FROM source_document WHERE id::text = $1`, sourceID).Scan(&s)
		return s
	}

	// Labels: the owner's upload is owner, a key's is verified
	own := upload(alice, "")
	if own.Code != http.StatusAccepted || senderOf(jsonField(own, "source_id")) != ingest.SenderOwner {
		t.Errorf("owner upload = %d, sender %q", own.Code, senderOf(jsonField(own, "source_id")))
	}
	if w := upload(key, ""); senderOf(jsonField(w, "source_id")) != ingest.SenderVerified {
		t.Errorf("key upload sender = %q", senderOf(jsonField(w, "source_id")))
	}
	if w := upload(alice, "unknown"); w.Code != http.StatusBadRequest {
		t.Errorf("a person setting sender = %d", w.Code)
	}

	// A key forwarding a stranger's file: stored, held, and no job queued
	queued := len(p.jobs.msgs)
	w := upload(key, "unknown")
	if w.Code != http.StatusAccepted || jsonField(w, "status") != ingest.StatusHeld {
		t.Fatalf("unknown sender upload = %d %s", w.Code, w.Body)
	}
	held := jsonField(w, "source_id")
	if len(p.jobs.msgs) != queued {
		t.Error("a job was queued for an unknown sender's file")
	}
	if body := p.do(alice, "GET", base+"/inbox", "", nil).Body.String(); !strings.Contains(body, held) || !strings.Contains(body, `"reason":"unknown_sender"`) {
		t.Errorf("inbox = %s", body)
	}

	lib, err := processor.LoadPromptLibrary("../../prompts", e.ontology)
	if err != nil {
		t.Fatal(err)
	}
	sources := ingest.NewStore(e.db).WithSealer(e.vault)
	run := func(name string, job *models.DocumentJob) (*processor.Result, error) {
		d := processor.NewDocumentProcessor(&namedProvider{patient: name}, e.ontology, lib, sources,
			ingest.NewWriter(e.db, e.facts).WithSealer(e.vault), e.facts).WithNameCheck(inbox.New(e.db, e.vault))
		return d.Process(ctx, job, []byte("synthetic clinic note"))
	}
	lastJob := func() *models.DocumentJob {
		j, err := models.DocumentJobFromJSON(p.jobs.msgs[len(p.jobs.msgs)-1])
		if err != nil {
			t.Fatal(err)
		}
		return j
	}

	// A stray job for a held document is dropped
	if _, err := run("Asha Rao", &models.DocumentJob{TenantID: tenantID, PatientID: patientID, SourceID: held, MimeType: "text/plain"}); !errors.Is(err, ingest.ErrHeld) {
		t.Errorf("processing a held document: %v", err)
	}

	// Accepting queues it; the name check still runs, and holds a document naming someone else
	if w := p.do(alice, "POST", base+"/inbox/"+held+"/acceptance", "", nil); w.Code != http.StatusAccepted {
		t.Fatalf("accept = %d %s", w.Code, w.Body)
	}
	job := lastJob()
	if job.SourceID != held || job.NameConfirmed {
		t.Errorf("job = %+v", job)
	}
	res, err := run("Ravi Kumar", job)
	if err != nil || res.Status != events.StatusHeld {
		t.Fatalf("wrong person = %+v %v", res, err)
	}
	var facts int
	e.db.QueryRow(ctx, `SELECT COUNT(*) FROM patient_fact WHERE source_id::text = $1`, held).Scan(&facts)
	if facts != 0 {
		t.Errorf("%d facts stored from a document naming someone else", facts)
	}
	if body := p.do(alice, "GET", base+"/inbox", "", nil).Body.String(); !strings.Contains(body, `"reason":"wrong_person"`) {
		t.Errorf("inbox = %s", body)
	}

	// Another record's owner sees and accepts nothing here
	p.json(carol, "POST", "/v1/patients", `{"role":"owner"}`)
	if w := p.do(carol, "GET", base+"/inbox", "", nil); w.Code != http.StatusNotFound {
		t.Errorf("another person's inbox = %d", w.Code)
	}
	if w := p.do(carol, "POST", base+"/inbox/"+held+"/acceptance", "", nil); w.Code != http.StatusNotFound {
		t.Errorf("another person accepting = %d", w.Code)
	}

	// The owner confirms it is theirs: stored this time
	if w := p.do(alice, "POST", base+"/inbox/"+held+"/acceptance", "", nil); w.Code != http.StatusAccepted {
		t.Fatalf("second accept = %d %s", w.Code, w.Body)
	}
	if job = lastJob(); !job.NameConfirmed {
		t.Error("acceptance after a wrong-person hold does not confirm the name")
	}
	if res, err = run("Ravi Kumar", job); err != nil || res.FactsStored != 1 {
		t.Fatalf("after confirming = %+v %v", res, err)
	}
	if w := p.do(alice, "POST", base+"/inbox/"+held+"/acceptance", "", nil); w.Code != http.StatusConflict {
		t.Errorf("accepting a processed document = %d", w.Code)
	}
	if body := p.do(alice, "GET", base+"/inbox", "", nil).Body.String(); strings.Contains(body, held) {
		t.Errorf("inbox after processing = %s", body)
	}

	// A matching name goes straight through
	other := upload(key, "")
	if res, err = run("RAO, ASHA", lastJob()); err != nil || res.FactsStored != 1 {
		t.Errorf("matching name = %+v %v (source %s)", res, err, jsonField(other, "source_id"))
	}
}

func TestFactReviews(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	p := newPeople(t, e)
	alice, bob, vic := p.token("rv-alice"), p.token("rv-bob"), p.token("rv-vic")
	patientID := p.json(alice, "POST", "/v1/patients", `{"role":"owner"}`)["patient_id"].(string)
	base := "/v1/patients/" + patientID
	tenantID := tenantOf(t, e, patientID)
	ids := p.json(alice, "POST", base+"/facts", `{"facts":[
		{"fact_type":"FACT_ALLERGY","raw_name":"Penicillin","assertion":"present","status":"active","data":{"allergen":"Penicillin","reaction":"rash"},"tags":["FACT_ALLERGY"],"confidence":0.9},
		{"fact_type":"FACT_CONDITION","raw_name":"Asthma","assertion":"present","status":"active","tags":["FACT_CONDITION"],"confidence":0.9}]}`)["fact_ids"].([]interface{})
	allergy, condition := ids[0].(string), ids[1].(string)

	for _, who := range []struct{ token, role string }{{bob, "caregiver"}, {vic, "viewer"}} {
		id := p.json(who.token, "GET", "/v1/me", "")["principal_id"].(string)
		p.json(alice, "POST", base+"/grants", `{"principal_id":"`+id+`","role":"`+who.role+`"}`)
	}
	review := func(token, factID, decision string) int {
		return p.do(token, "POST", base+"/facts/"+factID+"/reviews", "application/json", []byte(`{"decision":"`+decision+`"}`)).Code
	}
	if c := review(vic, allergy, "confirmed"); c != http.StatusForbidden {
		t.Errorf("viewer review = %d", c)
	}
	key, _, _ := p.tenants.CreateAPIKey(ctx, tenantID, "writer", []string{"write"})
	if c := review(key, allergy, "confirmed"); c != http.StatusUnauthorized && c != http.StatusForbidden {
		t.Errorf("key review = %d (reviews are a person's)", c)
	}
	if c := review(alice, allergy, "maybe"); c != http.StatusUnprocessableEntity && c != http.StatusBadRequest {
		t.Errorf("bad decision = %d", c)
	}
	if c := review(bob, allergy, "confirmed"); c != http.StatusCreated {
		t.Errorf("caregiver confirm = %d", c)
	}
	if c := review(alice, condition, "rejected"); c != http.StatusCreated {
		t.Fatalf("owner reject = %d", c)
	}

	// Each decision is an event, carrying IDs only
	var reviewed int
	e.db.QueryRow(ctx, `SELECT COUNT(*) FROM event_outbox WHERE tenant_id = $1 AND convert_from(payload, 'UTF8')::jsonb->>'type' = 'fact.reviewed'
		AND position('Asthma' in convert_from(payload, 'UTF8')) = 0`, tenantID).Scan(&reviewed)
	if reviewed != 2 {
		t.Errorf("fact.reviewed events = %d, want 2", reviewed)
	}

	// The rejected fact leaves the current views and stays in the history
	current := p.do(alice, "GET", base+"/facts", "", nil).Body.String()
	if strings.Contains(current, condition) || !strings.Contains(current, `"review":"confirmed"`) {
		t.Errorf("current facts = %s", current)
	}
	if hist := p.do(alice, "GET", base+"/facts?include_superseded=true", "", nil).Body.String(); !strings.Contains(hist, condition) || !strings.Contains(hist, `"review":"rejected"`) {
		t.Errorf("history = %s", hist)
	}
	if summary := p.do(alice, "GET", base+"/visit-summary", "", nil).Body.String(); strings.Contains(summary, "Asthma") {
		t.Errorf("visit summary shows a rejected fact: %s", summary)
	}
	conds, _ := e.facts.ActiveConditions(ctx, tenantID, patientID)
	if len(conds) != 0 {
		t.Errorf("active conditions = %d", len(conds))
	}

	// A later decision counts: confirming it again restores it
	if c := review(alice, condition, "confirmed"); c != http.StatusCreated {
		t.Fatalf("re-confirm = %d", c)
	}
	if !strings.Contains(p.do(alice, "GET", base+"/facts", "", nil).Body.String(), condition) {
		t.Error("a fact confirmed after rejection is not current")
	}
	if body := p.do(vic, "GET", base+"/facts/"+condition+"/reviews", "", nil).Body.String(); strings.Count(body, `"decision"`) != 2 {
		t.Errorf("reviews = %s", body)
	}

	// A correction is recorded as a review of the original
	p.json(alice, "POST", base+"/facts/"+allergy+"/corrections", `{"reason":"spelling","raw_name":"Penicillin allergy"}`)
	if body := p.do(alice, "GET", base+"/facts/"+allergy+"/reviews", "", nil).Body.String(); !strings.Contains(body, `"decision":"corrected"`) {
		t.Errorf("reviews after correction = %s", body)
	}
	if c := review(alice, allergy, "confirmed"); c != http.StatusConflict {
		t.Errorf("reviewing a corrected fact = %d", c)
	}

	// Another record cannot review this record's facts
	carol := p.token("rv-carol")
	carolRecord := p.json(carol, "POST", "/v1/patients", `{"role":"owner"}`)["patient_id"].(string)
	if w := p.do(carol, "POST", "/v1/patients/"+carolRecord+"/facts/"+condition+"/reviews", "application/json", []byte(`{"decision":"rejected"}`)); w.Code != http.StatusNotFound {
		t.Errorf("reviewing another record's fact = %d", w.Code)
	}
}

func jsonField(w *httptest.ResponseRecorder, key string) string {
	var m map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &m)
	v, _ := m[key].(string)
	return v
}
