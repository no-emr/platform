package processor

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/pkg/ai"
	"github.com/no-emr/platform/pkg/models"
)

const rxExtraction = `{"source_type":"prescription_image","facts":[
 {"id":"acn_med_001","fact_type":"FACT_MEDICATION","raw_name":"Metformin 500mg BID","assertion":"present","data":{"drug_name_raw":"Metformin","dose_value":500,"dose_unit":"mg","frequency":"BID","start_date":"2026-01-02"},
  "tags":["FACT_MEDICATION","MEDCLASS_BIGUANIDE","MEDCLASS_INVENTED"],"confidence":0.95,
  "links":[{"target":"rec_1","relationship":"caution_due_to","rationale":"renal clearance"},
           {"target":"acn_cond_404","relationship":"indicated_for"}]}],
 "extraction_notes":"clear"}`

type fakeProvider struct {
	calls     []*ai.GenerateRequest
	classify  string
	extract   string
	chat      string
	extractEr error
}

func (f *fakeProvider) Generate(_ context.Context, req *ai.GenerateRequest) (*ai.GenerateResponse, error) {
	f.calls = append(f.calls, req)
	text := f.chat
	switch {
	case req.JSONOutput:
		if f.extractEr != nil {
			return nil, f.extractEr
		}
		text = f.extract
	case req.MaxTokens == classifyMaxTokens:
		text = f.classify
	}
	return &ai.GenerateResponse{Text: text, Model: "fake-model", Provider: "fake", InputTokens: 10, OutputTokens: 20}, nil
}
func (f *fakeProvider) Name() string                      { return "fake" }
func (f *fakeProvider) HealthCheck(context.Context) error { return nil }

type fakeSources struct {
	started  []string
	failures []ingest.ExtractionLog
	done     bool
}

func (f *fakeSources) StartProcessing(_ context.Context, _, sourceID, patientID, documentType string) error {
	if f.done {
		return ingest.ErrAlreadyProcessed
	}
	f.started = append(f.started, sourceID+"|"+patientID+"|"+documentType)
	return nil
}
func (f *fakeSources) LatestExtraction(context.Context, string, string) (*ingest.ExtractionSummary, error) {
	return &ingest.ExtractionSummary{Status: "partial", SourceType: "prescription_image", FactsExtracted: 2, FactsStored: 1}, nil
}
func (f *fakeSources) RecordFailure(_ context.Context, l ingest.ExtractionLog) error {
	f.failures = append(f.failures, l)
	return nil
}

type fakeWriter struct {
	log   ingest.ExtractionLog
	facts []clinical.NewFact
	links []clinical.PreparedLink
	err   error
}

func (f *fakeWriter) Commit(_ context.Context, log ingest.ExtractionLog, outcome clinical.Outcome) ([]string, error) {
	f.log, f.facts, f.links = log, outcome.Facts, outcome.Links
	if f.err != nil {
		return nil, f.err
	}
	ids := make([]string, len(outcome.Facts))
	for i := range ids {
		ids[i] = "fact-" + string(rune('a'+i))
	}
	return ids, nil
}

// fakeRecord holds one existing lab: eGFR 35
type fakeRecord struct{}

func (fakeRecord) CurrentMedications(context.Context, string, string) ([]clinical.StoredFact, error) {
	return nil, nil
}
func (fakeRecord) ActiveConditions(context.Context, string, string) ([]clinical.StoredFact, error) {
	return nil, nil
}
func (fakeRecord) Allergies(context.Context, string, string) ([]clinical.StoredFact, error) {
	return nil, nil
}
func (fakeRecord) QueryFacts(context.Context, clinical.FactQuery) ([]clinical.StoredFact, int, error) {
	return []clinical.StoredFact{{FactID: "lab-uuid-1", FactType: "FACT_LAB", RawName: "eGFR 35", TS: time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC)}}, 1, nil
}

func newTestExtractor(t *testing.T, provider *fakeProvider, sources *fakeSources, writer *fakeWriter) *DocumentProcessor {
	t.Helper()
	lib, o := loadLibrary(t)
	return NewDocumentProcessor(provider, o, lib, sources, writer, fakeRecord{})
}

func docJob() *models.DocumentJob {
	return &models.DocumentJob{
		TenantID: "tenant-1", PatientID: "patient-1", SourceID: "src-1", MimeType: "image/png",
		Note: "my new prescription", ClientRef: "ref-1", ReceivedAt: time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC),
	}
}

func TestDocument_ExtractsStoresAndSummarizes(t *testing.T) {
	provider := &fakeProvider{classify: "prescription_image", extract: rxExtraction}
	sources := &fakeSources{}
	writer := &fakeWriter{}
	d := newTestExtractor(t, provider, sources, writer)

	res, err := d.Process(context.Background(), docJob(), []byte("png"))
	if err != nil {
		t.Fatalf("Process() error = %v", err)
	}
	if res.Extraction == nil || len(res.Extraction.Facts) != 1 || res.Status != "partial" || res.FactsStored != 1 ||
		len(res.FactIDs) != 1 || res.LinksStored != 1 || res.SourceType != "prescription_image" {
		t.Errorf("result = %+v", res)
	}
	if len(sources.started) != 1 || sources.started[0] != "src-1|patient-1|prescription_image" {
		t.Errorf("started = %v", sources.started)
	}
	if len(writer.facts) != 1 || strings.Join(writer.facts[0].Tags, ",") != "FACT_MEDICATION,MEDCLASS_BIGUANIDE,ASSERT_PRESENT" {
		t.Fatalf("stored facts = %+v", writer.facts)
	}
	if f := writer.facts[0]; f.Assertion != "present" || f.Status != "active" || f.TSSource != "stated" || f.LocalID != "acn_med_001" {
		t.Errorf("envelope = %s %s %s %s", f.Assertion, f.Status, f.TSSource, f.LocalID)
	}
	if len(writer.links) != 1 || writer.links[0].TargetFactID != "lab-uuid-1" || writer.links[0].Type != "caution_due_to" ||
		writer.links[0].Rationale != "renal clearance" || writer.log.LinksExtracted != 2 || writer.log.LinksStored != 1 {
		t.Errorf("links = %+v, log = %+v", writer.links, writer.log)
	}
	if writer.log.Status != "partial" || strings.Join(writer.log.RejectedTags, ",") != "MEDCLASS_INVENTED" ||
		writer.log.FactsExtracted != 1 || writer.log.FactsStored != 1 || writer.log.PromptVersion == "" {
		t.Errorf("log = %+v", writer.log)
	}
	if !writer.facts[0].TS.Equal(time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("fact ts = %v", writer.facts[0].TS)
	}
	extractCall := provider.calls[len(provider.calls)-1]
	if extractCall.Media[0].MimeType != "image/png" || !strings.Contains(extractCall.SystemPrompt, "MEDCLASS_BIGUANIDE") {
		t.Error("extraction call missing real MIME type or prescription vocabulary")
	}
	if !strings.Contains(extractCall.MessageText, "The sender wrote: my new prescription") {
		t.Errorf("note missing from the user message: %q", extractCall.MessageText)
	}
	if !strings.Contains(extractCall.MessageText, "rec_1 | FACT_LAB | 2025-12-01 | eGFR 35") || strings.Contains(extractCall.SystemPrompt, "rec_1 |") {
		t.Errorf("existing record must be in the user message only: %q", extractCall.MessageText)
	}
	if !strings.Contains(extractCall.SystemPrompt, "# FACT LINK TYPES") {
		t.Error("system prompt missing link types")
	}
}

func TestDocument_InvalidJSONRecordsFailure(t *testing.T) {
	provider := &fakeProvider{classify: "lab_pdf", extract: "I cannot read this"}
	sources := &fakeSources{}
	writer := &fakeWriter{}
	d := newTestExtractor(t, provider, sources, writer)

	res, err := d.Process(context.Background(), docJob(), []byte("pdf"))
	if err != nil {
		t.Fatalf("Process() error = %v", err)
	}
	if res.Status != "failed" {
		t.Errorf("result = %+v", res)
	}
	if len(sources.failures) != 1 || string(sources.failures[0].RawOutput) != "I cannot read this" {
		t.Errorf("failures = %+v", sources.failures)
	}
	if writer.facts != nil {
		t.Error("nothing should be committed")
	}
}

func TestDocument_ModelErrorIsAFailedResult(t *testing.T) {
	provider := &fakeProvider{classify: "prescription_image", extractEr: errors.New("quota")}
	sources := &fakeSources{}
	d := newTestExtractor(t, provider, sources, &fakeWriter{})

	res, err := d.Process(context.Background(), docJob(), []byte("png"))
	if err != nil || res.Status != "failed" || len(sources.failures) != 1 {
		t.Errorf("res = %+v, err = %v, failures = %d", res, err, len(sources.failures))
	}
}

func TestDocument_CommitErrorIsRetried(t *testing.T) {
	provider := &fakeProvider{classify: "prescription_image", extract: rxExtraction}
	sources := &fakeSources{}
	d := newTestExtractor(t, provider, sources, &fakeWriter{err: errors.New("db down")})

	if _, err := d.Process(context.Background(), docJob(), []byte("png")); err == nil {
		t.Error("commit failure must be returned so the bus retries")
	}
	if len(sources.failures) != 1 {
		t.Errorf("failures = %d", len(sources.failures))
	}
}

func TestDocument_AlreadyProcessedReplays(t *testing.T) {
	provider := &fakeProvider{classify: "prescription_image"}
	d := newTestExtractor(t, provider, &fakeSources{done: true}, &fakeWriter{})

	res, err := d.Process(context.Background(), docJob(), []byte("png"))
	if err != nil || !res.Replayed || res.Status != "partial" || res.FactsStored != 1 {
		t.Errorf("res = %+v, err = %v", res, err)
	}
	for _, c := range provider.calls {
		if c.JSONOutput {
			t.Error("a replayed document must not be extracted again")
		}
	}
}

func TestDocument_AudioSkipsClassifier(t *testing.T) {
	provider := &fakeProvider{extract: `{"facts":[]}`}
	sources := &fakeSources{}
	d := newTestExtractor(t, provider, sources, &fakeWriter{}).WithTranscriber(&fakeTranscriber{text: "no change"})
	job := docJob()
	job.MimeType = "audio/ogg"

	// One model call: the extraction, with no classifier before it
	if _, err := d.Process(context.Background(), job, []byte("ogg")); err != nil {
		t.Fatal(err)
	}
	if len(provider.calls) != 1 || !strings.HasSuffix(sources.started[0], "voice_note") {
		t.Errorf("calls = %d, started = %v", len(provider.calls), sources.started)
	}
}

func TestDocument_TypeHintSkipsClassifier(t *testing.T) {
	provider := &fakeProvider{extract: `{"facts":[]}`}
	sources := &fakeSources{}
	d := newTestExtractor(t, provider, sources, &fakeWriter{})
	job := docJob()
	job.DocumentType = "lab_pdf"

	if _, err := d.Process(context.Background(), job, []byte("pdf")); err != nil {
		t.Fatal(err)
	}
	if len(provider.calls) != 1 || !strings.HasSuffix(sources.started[0], "lab_pdf") {
		t.Errorf("calls = %d, started = %v", len(provider.calls), sources.started)
	}
}

// The model's reasoning counts as output: the classifier needs room beyond the
// label, and an unusable answer falls back to the prescription prompt
func TestDocument_Classifier(t *testing.T) {
	for answer, want := range map[string]string{
		"lab_pdf": "lab_pdf", "Clinical_Note.": "clinical_note", "unknown": "prescription_image", "": "prescription_image",
	} {
		provider := &fakeProvider{classify: answer, extract: `{"facts":[]}`}
		sources := &fakeSources{}
		d := newTestExtractor(t, provider, sources, &fakeWriter{})
		if _, err := d.Process(context.Background(), docJob(), []byte("img")); err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(sources.started[0], "|"+want) {
			t.Errorf("answer %q: started = %v, want %s", answer, sources.started, want)
		}
		if c := provider.calls[0]; c.MaxTokens < 1000 || !c.LowEffort {
			t.Errorf("classifier request: max tokens %d, low effort %v", c.MaxTokens, c.LowEffort)
		}
	}
}
