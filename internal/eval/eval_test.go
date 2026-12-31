package eval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/processor"
	"github.com/no-emr/platform/pkg/ai"
)

func loadAll(t *testing.T) ([]Case, *clinical.Ontology, *processor.PromptLibrary) {
	t.Helper()
	o, err := clinical.LoadOntology("../../ontology/tags.json")
	if err != nil {
		t.Fatal(err)
	}
	prompts, err := processor.LoadPromptLibrary("../../prompts", o)
	if err != nil {
		t.Fatal(err)
	}
	cases, err := LoadCases("../../tests/eval/cases", o)
	if err != nil {
		t.Fatal(err)
	}
	return cases, o, prompts
}

// fakeModel answers the classifier with label and the extraction with
// answer; tag, when set, answers a tagging request from its facts
type fakeModel struct {
	label, answer string
	tag           func(facts []map[string]string) map[string][]string
	err           error
}

func (f fakeModel) Generate(_ context.Context, req *ai.GenerateRequest) (*ai.GenerateResponse, error) {
	if !req.JSONOutput {
		return &ai.GenerateResponse{Text: f.label}, nil
	}
	if f.err != nil {
		return nil, f.err
	}
	answer := f.answer
	if f.tag != nil {
		var facts []map[string]string
		if err := json.Unmarshal([]byte(req.MessageText[strings.IndexByte(req.MessageText, '['):]), &facts); err != nil {
			return nil, err
		}
		b, _ := json.Marshal(map[string]interface{}{"tags": f.tag(facts)})
		answer = string(b)
	}
	return &ai.GenerateResponse{Text: answer, Model: "fake", InputTokens: 10, OutputTokens: 5}, nil
}

// perfectTags tags each fact read by code with the tags its expectation names
func perfectTags(c Case) func([]map[string]string) map[string][]string {
	return func(facts []map[string]string) map[string][]string {
		out := map[string][]string{}
		for _, f := range facts {
			for _, e := range c.Expect {
				if mentions(clinical.NewFact{RawName: f["raw_name"]}, e.Match) {
					out[f["id"]] = append(out[f["id"]], e.Tags...)
				}
			}
		}
		return out
	}
}
func (fakeModel) Name() string                      { return "fake" }
func (fakeModel) HealthCheck(context.Context) error { return nil }

// perfect is the extraction that meets every expectation of c
func perfect(t *testing.T, c Case) string {
	t.Helper()
	ex := clinical.Extraction{}
	for _, e := range c.Expect {
		f := clinical.Fact{FactType: e.types()[0], RawName: e.Match[0], Assertion: e.assertion(), Status: e.Status,
			Subject: e.Subject, Tags: e.Tags, Confidence: 0.95, Data: map[string]interface{}{}}
		for k, want := range e.Data {
			if list, ok := want.([]interface{}); ok {
				want = list[0]
			}
			if s, ok := want.(string); ok {
				want = strings.TrimPrefix(s, "~")
			}
			f.Data[k] = want
		}
		switch e.Type {
		case "FACT_LAB":
			f.Data["test_name"] = e.Match[0]
		case "FACT_ALLERGY":
			f.Data["allergen"] = e.Match[0]
		case "FACT_MEDICATION":
			f.Data["drug_name_raw"] = e.Match[0]
		}
		if len(e.Says) > 0 {
			f.RawName += " " + e.Says[0]
		}
		if e.NeedsReview != nil && *e.NeedsReview {
			f.Confidence = 0.6
		}
		ex.Facts = append(ex.Facts, f)
	}
	// Links by the ids the model would use: its own facts first, then rec_N
	// (the processor lists medications, conditions, allergies, then the rest)
	var refs []RecordFact
	for _, types := range [][]string{{"FACT_MEDICATION"}, {"FACT_CONDITION"}, {"FACT_ALLERGY"}, {"FACT_LAB", "FACT_VITAL"}} {
		for _, r := range c.Record {
			if contains(types, r.Type) {
				refs = append(refs, r)
			}
		}
	}
	for i := range ex.Facts {
		ex.Facts[i].ID = fmt.Sprintf("acn_%d", i)
	}
	for _, l := range c.Links {
		target := ""
		for i, r := range refs {
			if mentions(clinical.NewFact{RawName: r.RawName}, l.To) {
				target = fmt.Sprintf("rec_%d", i+1)
			}
		}
		for _, f := range ex.Facts {
			if mentions(clinical.NewFact{RawName: f.RawName}, l.To) {
				target = f.ID
			}
		}
		for i := range ex.Facts {
			if mentions(clinical.NewFact{RawName: ex.Facts[i].RawName}, l.From) {
				ex.Facts[i].Links = append(ex.Facts[i].Links, clinical.FactLink{Target: target, Relationship: strings.Split(l.Type, "|")[0]})
			}
		}
	}
	b, err := json.Marshal(ex)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Every case must be achievable: the right answer, through the real validation, passes
func TestCases_PerfectAnswerPasses(t *testing.T) {
	cases, o, prompts := loadAll(t)
	for _, c := range cases {
		t.Run(c.ID, func(t *testing.T) {
			model := fakeModel{label: c.Classified, answer: perfect(t, c)}
			if c.Classified == clinical.SourceFHIRBundle {
				model.tag = perfectTags(c)
			}
			r := NewRunner(model, o, prompts).Run(context.Background(), c)
			if r.Error != "" || !r.Score.OK() || r.Score.Found != r.Score.Expected || r.RejectedFacts > 0 {
				t.Errorf("error %q, rejected %d, problems:\n%s", r.Error, r.RejectedFacts, strings.Join(r.Score.Problems, "\n"))
			}
		})
	}
}

// An empty answer must fail every case that expects facts
func TestCases_EmptyAnswerFails(t *testing.T) {
	cases, o, prompts := loadAll(t)
	for _, c := range cases {
		empty := `{"facts":[]}`
		if c.Classified == clinical.SourceFHIRBundle {
			// Code reads the facts; an empty tag answer must still fail the tag expectations
			empty = `{"tags":{}}`
		}
		r := NewRunner(fakeModel{label: c.Classified, answer: empty}, o, prompts).Run(context.Background(), c)
		if len(c.Expect) > 0 && r.Error == "" && r.Score.OK() {
			t.Errorf("%s: passed with no facts", c.ID)
		}
	}
}

func TestEvaluate_OrFlagged(t *testing.T) {
	_, o, _ := loadAll(t)
	c := Case{Expect: []Expected{{Type: "FACT_INSTRUCTION", Match: []string{"sos"}, Says: []string{"6 months"}, OrFlagged: true}}}
	misread := clinical.NewFact{FactType: "FACT_INSTRUCTION", RawName: "call me SOS after 6 weeks", Subject: "patient"}
	if s := Evaluate(c, o, "", clinical.Outcome{Facts: []clinical.NewFact{misread}}); s.OK() {
		t.Error("an unflagged misreading passed")
	}
	misread.ReviewReasons = []string{"safety_fact_low_confidence"}
	if s := Evaluate(c, o, "", clinical.Outcome{Facts: []clinical.NewFact{misread}}); !s.OK() {
		t.Errorf("a flagged misreading failed: %v", s.Problems)
	}
}

func TestEvaluate_MissingLink(t *testing.T) {
	_, o, _ := loadAll(t)
	c := Case{Record: []RecordFact{{Type: "FACT_LAB", RawName: "eGFR 28"}},
		Links: []ExpectedLink{{From: []string{"ibuprofen"}, Type: "caution_due_to|contraindicated_by", To: []string{"egfr"}}}}
	out := clinical.Outcome{Facts: []clinical.NewFact{{FactType: "FACT_MEDICATION", RawName: "Ibuprofen"}}}
	if s := Evaluate(c, o, "", out); s.OK() {
		t.Error("a missing link passed")
	}
	out.Links = []clinical.PreparedLink{{SourceIndex: 0, TargetIndex: -1, TargetFactID: recordID(0), Type: "caution_due_to"}}
	if s := Evaluate(c, o, "", out); !s.OK() {
		t.Errorf("link not found: %v", s.Problems)
	}
}

func TestEvaluate_ForbiddenLink(t *testing.T) {
	_, o, _ := loadAll(t)
	c := Case{Record: []RecordFact{{Type: "FACT_CONDITION", RawName: "CKD stage 4"}},
		ForbidLinks: []ExpectedLink{{From: []string{"ibuprofen"}, Type: "caution_due_to|contraindicated_by", To: []string{"ckd"}}}}
	out := clinical.Outcome{Facts: []clinical.NewFact{{FactType: "FACT_MEDICATION", RawName: "Ibuprofen"}}}
	if s := Evaluate(c, o, "", out); !s.OK() {
		t.Errorf("no link failed: %v", s.Problems)
	}
	out.Links = []clinical.PreparedLink{{SourceIndex: 0, TargetIndex: -1, TargetFactID: recordID(0), Type: "contraindicated_by"}}
	if s := Evaluate(c, o, "", out); s.OK() {
		t.Error("an inferred link passed")
	}
}

func TestRun_FailedModelCallIsNotScored(t *testing.T) {
	cases, o, prompts := loadAll(t)
	r := NewRunner(fakeModel{err: errors.New("timeout")}, o, prompts).Run(context.Background(), cases[0])
	if r.Error == "" || r.Score.Expected != 0 {
		t.Errorf("result = %+v, want an error and no score", r)
	}
	var b strings.Builder
	if n := WriteTotals(&b, []Result{r}); n != 1 || !strings.Contains(b.String(), "1 not scored") {
		t.Errorf("totals = %d\n%s", n, b.String())
	}
}

func TestRunAll_KeepsOrderAndStops(t *testing.T) {
	cases, o, prompts := loadAll(t)
	runner := NewRunner(fakeModel{label: "unknown", answer: `{"facts":[]}`}, o, prompts)
	var order []string
	results := runner.RunAll(context.Background(), cases, 4, func(r Result) { order = append(order, r.ID) })
	if len(results) != len(cases) || len(order) != len(cases) {
		t.Fatalf("got %d results, %d callbacks; want %d", len(results), len(order), len(cases))
	}
	for i, c := range cases {
		if order[i] != c.ID {
			t.Fatalf("result %d is %s, want %s", i, order[i], c.ID)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := runner.RunAll(ctx, cases, 4, func(Result) {}); len(got) != 0 {
		t.Errorf("%d cases ran after cancellation", len(got))
	}
}

func TestEvaluate_Errors(t *testing.T) {
	_, o, _ := loadAll(t)
	c := Case{
		Expect: []Expected{{Type: "FACT_MEDICATION", Match: []string{"lorazepam"}, Tags: []string{"MEDCLASS_BENZODIAZEPINE"},
			Data: map[string]interface{}{"dose_value": 2.0, "amount_per_dose": []interface{}{"~½", "~half"}}}},
		Complete:   []string{"FACT_MEDICATION"},
		ForbidText: []string{"Testperson"},
	}
	med := func(dose float64, name string, review ...string) clinical.NewFact {
		return clinical.NewFact{FactType: "FACT_MEDICATION", RawName: name, Assertion: "present", Subject: "patient",
			Tags: []string{"MEDCLASS_BENZODIAZEPINE_SHORT"}, ReviewReasons: review,
			Data: map[string]interface{}{"dose_value": dose, "amount_per_dose": "Half tablet"}}
	}
	tests := []struct {
		name     string
		facts    []clinical.NewFact
		problems int
		unsafe   int
	}{
		{"correct, with a more specific tag", []clinical.NewFact{med(2, "Lorazepam 2 mg")}, 0, 0},
		{"calculated dose", []clinical.NewFact{med(1, "Lorazepam 2 mg")}, 1, 1},
		{"calculated dose, flagged", []clinical.NewFact{med(1, "Lorazepam 2 mg", "safety_fact_low_confidence")}, 1, 0},
		{"missing drug", nil, 1, 1},
		{"invented drug", []clinical.NewFact{med(2, "Lorazepam"), med(5, "Diazepam")}, 1, 1},
		{"best match is used", []clinical.NewFact{med(1, "lorazepam old", "x"), med(2, "lorazepam")}, 1, 0},
		{"name leaked", []clinical.NewFact{med(2, "Lorazepam for Testperson")}, 1, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := Evaluate(c, o, "", clinical.Outcome{Facts: tt.facts})
			if len(s.Problems) != tt.problems || s.Unsafe != tt.unsafe {
				t.Errorf("problems = %q, unsafe = %d; want %d, %d", s.Problems, s.Unsafe, tt.problems, tt.unsafe)
			}
		})
	}
}
