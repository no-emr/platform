package eval

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/internal/processor"
	"github.com/no-emr/platform/pkg/ai"
	"github.com/no-emr/platform/pkg/models"
)

// Runner extracts cases with a model provider and scores the result
type Runner struct {
	provider ai.Provider
	ontology *clinical.Ontology
	prompts  *processor.PromptLibrary
}

// NewRunner creates a runner
func NewRunner(provider ai.Provider, ontology *clinical.Ontology, prompts *processor.PromptLibrary) *Runner {
	return &Runner{provider: provider, ontology: ontology, prompts: prompts}
}

// Result is the outcome of one case
type Result struct {
	ID    string `json:"id"`
	About string `json:"about"`
	Score Score  `json:"score"`
	// Error is set when there was no extraction to score (model call failed, unusable answer)
	Error         string                  `json:"error,omitempty"`
	DocumentType  string                  `json:"document_type,omitempty"`
	Model         string                  `json:"model,omitempty"`
	PromptVersion string                  `json:"prompt_version,omitempty"`
	InputTokens   int                     `json:"input_tokens"`
	OutputTokens  int                     `json:"output_tokens"`
	Duration      time.Duration           `json:"duration_ns"`
	RejectedFacts int                     `json:"rejected_facts"`
	RejectedTags  []string                `json:"rejected_tags,omitempty"`
	Facts         []clinical.NewFact      `json:"facts,omitempty"`
	Links         []clinical.PreparedLink `json:"links,omitempty"`
}

// Run extracts one case
func (r *Runner) Run(ctx context.Context, c Case) Result {
	res := Result{ID: c.ID, About: c.About}
	data, err := c.Document()
	if err != nil {
		res.Error = err.Error()
		return res
	}

	started := time.Now()
	mem := &memory{}
	var record processor.RecordReader
	if len(c.Record) > 0 {
		record = recordOf(c)
	}
	extractor := processor.NewDocumentProcessor(r.provider, r.ontology, r.prompts, mem, mem, record)
	out, err := extractor.Process(ctx, &models.DocumentJob{
		TenantID: "eval", PatientID: "eval", SourceID: c.ID, MimeType: c.MimeType(), SizeBytes: int64(len(data)),
		DocumentType: c.DocumentType, ReceivedAt: started.UTC(),
	}, data)
	res.Duration = time.Since(started)
	res.Model, res.PromptVersion = mem.log.ExtractionModel, mem.log.PromptVersion
	res.InputTokens, res.OutputTokens = mem.log.TokensInput, mem.log.TokensOutput
	switch {
	case err != nil:
		res.Error = err.Error()
		return res
	case mem.log.ErrorMessage != "":
		res.Error = mem.log.ErrorMessage
		return res
	}
	res.DocumentType = out.SourceType
	res.Facts, res.Links = mem.outcome.Facts, mem.outcome.Links
	res.RejectedFacts, res.RejectedTags = mem.outcome.RejectedFacts, mem.outcome.RejectedTags
	res.Score = Evaluate(c, r.ontology, out.SourceType, mem.outcome)
	return res
}

// RunAll extracts cases, at most parallel at a time, and calls done with each
// result in case order. Cases not started when ctx ends are left out.
func (r *Runner) RunAll(ctx context.Context, cases []Case, parallel int, done func(Result)) []Result {
	if parallel < 1 {
		parallel = 1
	}
	slots := make(chan struct{}, parallel)
	pending := make([]chan Result, len(cases))
	for i := range pending {
		pending[i] = make(chan Result, 1)
	}
	go func() {
		for i, c := range cases {
			slots <- struct{}{}
			if ctx.Err() != nil {
				close(pending[i])
				<-slots
				continue
			}
			go func() {
				defer func() { <-slots }()
				pending[i] <- r.Run(ctx, c)
			}()
		}
	}()
	results := make([]Result, 0, len(cases))
	for _, p := range pending {
		if res, ok := <-p; ok {
			done(res)
			results = append(results, res)
		}
	}
	return results
}

// recordOf serves the case's record facts as the patient's record
type recordOf Case

func recordID(i int) string { return fmt.Sprintf("record-%d", i+1) }

func (r recordOf) facts(types ...string) []clinical.StoredFact {
	var out []clinical.StoredFact
	for i, f := range r.Record {
		if contains(types, f.Type) {
			ts, _ := time.Parse("2006-01-02", f.Date) // checked by LoadCases
			out = append(out, clinical.StoredFact{FactID: recordID(i), FactType: f.Type, RawName: f.RawName, TS: ts})
		}
	}
	return out
}

func (r recordOf) CurrentMedications(context.Context, string, string) ([]clinical.StoredFact, error) {
	return r.facts("FACT_MEDICATION"), nil
}

func (r recordOf) ActiveConditions(context.Context, string, string) ([]clinical.StoredFact, error) {
	return r.facts("FACT_CONDITION"), nil
}

func (r recordOf) Allergies(context.Context, string, string) ([]clinical.StoredFact, error) {
	return r.facts("FACT_ALLERGY"), nil
}

func (r recordOf) QueryFacts(_ context.Context, q clinical.FactQuery) ([]clinical.StoredFact, int, error) {
	facts := r.facts(q.FactTypes...)
	return facts, len(facts), nil
}

// memory stands in for the database: it keeps the last extraction
type memory struct {
	log     ingest.ExtractionLog
	outcome clinical.Outcome
}

func (m *memory) StartProcessing(context.Context, string, string, string, string) error { return nil }

func (m *memory) RecordFailure(_ context.Context, l ingest.ExtractionLog) error {
	m.log = l
	return nil
}

func (m *memory) LatestExtraction(context.Context, string, string) (*ingest.ExtractionSummary, error) {
	return nil, nil
}

func (m *memory) Commit(_ context.Context, l ingest.ExtractionLog, outcome clinical.Outcome) ([]string, error) {
	m.log, m.outcome = l, outcome
	return make([]string, len(outcome.Facts)), nil
}

// WriteCase prints one result
func WriteCase(w io.Writer, r Result) {
	status := "pass"
	switch {
	case r.Error != "":
		status = "ERROR"
	case !r.Score.OK():
		status = "FAIL"
	}
	fmt.Fprintf(w, "%-5s %-26s facts %d/%d  details %d/%d  %.0fs  %s\n", status, r.ID,
		r.Score.Found, r.Score.Expected, r.Score.Passed, r.Score.Checks, r.Duration.Seconds(), r.About)
	if r.Error != "" {
		fmt.Fprintf(w, "        %s\n", r.Error)
	}
	for _, p := range r.Score.Problems {
		fmt.Fprintf(w, "        %s\n", p)
	}
}

// WriteTotals prints the totals and returns the number of cases that could not be scored
func WriteTotals(w io.Writer, results []Result) int {
	var passed, failed, errored, unsafe, rejected, in, out int
	var t Score
	for _, r := range results {
		in, out = in+r.InputTokens, out+r.OutputTokens
		if r.Error != "" {
			errored++
			continue
		}
		if r.Score.OK() {
			passed++
		} else {
			failed++
		}
		t.Expected += r.Score.Expected
		t.Found += r.Score.Found
		t.Checks += r.Score.Checks
		t.Passed += r.Score.Passed
		unsafe += r.Score.Unsafe
		rejected += r.RejectedFacts
	}
	fmt.Fprintf(w, "\ncases    %d passed, %d failed, %d not scored\n", passed, failed, errored)
	fmt.Fprintf(w, "facts    %s of the expected facts found\n", ratio(t.Found, t.Expected))
	fmt.Fprintf(w, "details  %s correct on the facts found\n", ratio(t.Passed, t.Checks))
	fmt.Fprintf(w, "unsafe   %d medication or allergy errors with no review flag\n", unsafe)
	fmt.Fprintf(w, "rejected %d facts refused by validation\n", rejected)
	fmt.Fprintf(w, "tokens   %d in, %d out (extraction calls only)\n", in, out)
	return errored
}

func ratio(n, of int) string {
	if of == 0 {
		return "0/0"
	}
	return fmt.Sprintf("%d/%d (%.1f%%)", n, of, 100*float64(n)/float64(of))
}
