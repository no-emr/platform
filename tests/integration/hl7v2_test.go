//go:build integration

package integration

import (
	"context"
	"net/http"
	"os"
	"testing"

	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/internal/processor"
	"github.com/no-emr/platform/pkg/ai"
	"github.com/no-emr/platform/pkg/events"
	"github.com/no-emr/platform/pkg/models"
)

// tagsOnly answers the tagging call with no tags
type tagsOnly struct{ calls int }

func (p *tagsOnly) Generate(_ context.Context, _ *ai.GenerateRequest) (*ai.GenerateResponse, error) {
	p.calls++
	return &ai.GenerateResponse{Text: `{"tags":{}}`, Model: "stub", Provider: "stub"}, nil
}
func (p *tagsOnly) Name() string                      { return "stub" }
func (p *tagsOnly) HealthCheck(context.Context) error { return nil }

// An HL7 v2 message posted as a document is stored as hl7v2 and read by code
func TestHL7v2Intake(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	p := newPeople(t, e)
	alice := p.token("hl7-alice")
	patientID := p.json(alice, "POST", "/v1/patients", `{"role":"owner"}`)["patient_id"].(string)
	msg, err := os.ReadFile("../../internal/hl7v2/testdata/oru.hl7")
	if err != nil {
		t.Fatal(err)
	}

	w := p.do(alice, "POST", "/v1/patients/"+patientID+"/documents", "x-application/hl7-v2+er7", msg)
	if w.Code != http.StatusAccepted {
		t.Fatalf("upload = %d %s", w.Code, w.Body)
	}
	job, err := models.DocumentJobFromJSON(p.jobs.msgs[len(p.jobs.msgs)-1])
	if err != nil {
		t.Fatal(err)
	}
	lib, err := processor.LoadPromptLibrary("../../prompts", e.ontology)
	if err != nil {
		t.Fatal(err)
	}
	provider := &tagsOnly{}
	d := processor.NewDocumentProcessor(provider, e.ontology, lib, ingest.NewStore(e.db).WithSealer(e.vault),
		ingest.NewWriter(e.db, e.facts).WithSealer(e.vault), e.facts)
	res, err := d.Process(ctx, job, msg)
	if err != nil {
		t.Fatal(err)
	}
	if res.SourceType != "hl7v2" || res.Status == events.StatusFailed || res.FactsStored != 11 || provider.calls != 1 {
		t.Fatalf("result = %+v, model calls %d", res, provider.calls)
	}
	var docType, model string
	e.db.QueryRow(ctx, `SELECT document_type FROM source_document WHERE id::text = $1`, job.SourceID).Scan(&docType)
	e.db.QueryRow(ctx, `SELECT extraction_model FROM patient_fact WHERE source_id::text = $1 LIMIT 1`, job.SourceID).Scan(&model)
	if docType != "hl7v2" || model != "code:hl7v2; tags: stub" {
		t.Errorf("document_type %q, extraction_model %q", docType, model)
	}
}
