package processor

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/pkg/events"
	"github.com/no-emr/platform/pkg/models"
)

func TestHL7v2ReadByCodeTaggedByModel(t *testing.T) {
	msg, err := os.ReadFile("../hl7v2/testdata/oru.hl7")
	if err != nil {
		t.Fatal(err)
	}
	for _, mime := range []string{"x-application/hl7-v2+er7", "text/plain"} {
		provider := &fakeProvider{extract: `{"tags":{"hl7_6":["ALLERGEN_PENICILLIN"]}}`}
		writer := &fakeWriter{}
		job := docJob()
		job.MimeType = mime
		res, err := newTestExtractor(t, provider, &fakeSources{}, writer).Process(context.Background(), job, msg)
		if err != nil {
			t.Fatal(err)
		}
		if res.SourceType != clinical.SourceHL7v2 || res.Status == events.StatusFailed || len(writer.facts) == 0 {
			t.Fatalf("%s: result = %+v", mime, res)
		}
		// One call, tags only, and the patient's name never reaches the model
		if len(provider.calls) != 1 || len(provider.calls[0].Media) != 0 || strings.Contains(provider.calls[0].MessageText, "Sample") {
			t.Errorf("%s: model calls = %+v", mime, provider.calls)
		}
		if !strings.HasPrefix(writer.facts[0].ExtractionModel, "code:hl7v2; tags: fake-model") {
			t.Errorf("%s: provenance = %q", mime, writer.facts[0].ExtractionModel)
		}
	}
}

type upperReader struct{}

func (upperReader) Provenance() string { return "code:test" }
func (upperReader) Read(data []byte) (*clinical.Extraction, error) {
	return &clinical.Extraction{Facts: []clinical.Fact{{ID: "t1", FactType: "FACT_CONDITION", RawName: strings.ToUpper(string(data)),
		Assertion: "present", Status: "active", Tags: []string{"FACT_CONDITION"}, Confidence: 1}}}, nil
}

func TestWithReader(t *testing.T) {
	provider := &fakeProvider{extract: `{"tags":{}}`}
	writer := &fakeWriter{}
	job := docJob()
	job.MimeType = "text/plain"
	job.DocumentType = clinical.SourceClinicalNote
	d := newTestExtractor(t, provider, &fakeSources{}, writer).WithReader(clinical.SourceClinicalNote, upperReader{})
	if _, err := d.Process(context.Background(), job, []byte("asthma")); err != nil {
		t.Fatal(err)
	}
	if len(writer.facts) != 1 || writer.facts[0].RawName != "ASTHMA" || !strings.HasPrefix(writer.facts[0].ExtractionModel, "code:test") {
		t.Fatalf("facts = %+v", writer.facts)
	}
}

type fakeTranscriber struct {
	text string
	err  error
	got  string
}

func (f *fakeTranscriber) Model() string { return "fake-whisper" }
func (f *fakeTranscriber) Transcribe(_ context.Context, _ string, audio []byte, mime string) (string, error) {
	f.got = mime
	return f.text, f.err
}

func TestVoiceNotes(t *testing.T) {
	voice := func() *models.DocumentJob { j := docJob(); j.MimeType = "audio/ogg"; return j }

	// No transcriber: recorded as failed, no model call
	provider := &fakeProvider{}
	sources := &fakeSources{}
	res, err := newTestExtractor(t, provider, sources, &fakeWriter{}).Process(context.Background(), voice(), []byte("OggS"))
	if err != nil || res.Status != events.StatusFailed || len(provider.calls) != 0 ||
		len(sources.failures) != 1 || !strings.Contains(sources.failures[0].ErrorMessage, "no transcriber") {
		t.Fatalf("without a transcriber: %+v %v calls %d failures %+v", res, err, len(provider.calls), sources.failures)
	}

	// Transcribed, then read by the model as text with the voice prompt
	provider = &fakeProvider{extract: `{"source_type":"voice_note","facts":[{"id":"a","fact_type":"FACT_MEDICATION","raw_name":"metformin 500 mg twice a day",
		"assertion":"present","status":"active","data":{"medication_name":"metformin"},"tags":["FACT_MEDICATION"],"confidence":0.9}]}`}
	writer := &fakeWriter{}
	tr := &fakeTranscriber{text: "I started metformin 500 mg twice a day"}
	res, err = newTestExtractor(t, provider, &fakeSources{}, writer).WithTranscriber(tr).Process(context.Background(), voice(), []byte("OggS"))
	if err != nil || res.SourceType != clinical.SourceVoiceNote || len(writer.facts) != 1 || tr.got != "audio/ogg" {
		t.Fatalf("transcribed: %+v %v facts %d", res, err, len(writer.facts))
	}
	last := provider.calls[len(provider.calls)-1]
	// The transcript went to the model as text, and was cleared from memory after
	if len(last.Media) != 1 || last.Media[0].MimeType != "text/plain" || len(last.Media[0].Data) != len(tr.text) ||
		strings.Trim(string(last.Media[0].Data), "\x00") != "" {
		t.Errorf("extraction input = %+v", last.Media)
	}
	if !strings.Contains(last.SystemPrompt, "voice") {
		t.Error("the voice note prompt was not used")
	}
	if got := writer.facts[0].ExtractionModel; !strings.Contains(got, "transcribed by fake-whisper") {
		t.Errorf("provenance = %q", got)
	}

	// A failed transcription is recorded without the audio or any text
	sources = &fakeSources{}
	tr = &fakeTranscriber{err: errors.New("server answered 500")}
	res, _ = newTestExtractor(t, &fakeProvider{}, sources, &fakeWriter{}).WithTranscriber(tr).Process(context.Background(), voice(), []byte("OggS"))
	if res.Status != events.StatusFailed || !strings.Contains(sources.failures[0].ErrorMessage, "transcription failed") {
		t.Errorf("failed transcription: %+v %+v", res, sources.failures)
	}
	sources = &fakeSources{}
	res, _ = newTestExtractor(t, &fakeProvider{}, sources, &fakeWriter{}).WithTranscriber(&fakeTranscriber{text: "  "}).Process(context.Background(), voice(), []byte("OggS"))
	if res.Status != events.StatusFailed || !strings.Contains(sources.failures[0].ErrorMessage, "no speech") {
		t.Errorf("silence: %+v %+v", res, sources.failures)
	}
}
