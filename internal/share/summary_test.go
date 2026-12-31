package share

import (
	"context"
	"testing"
	"time"

	"github.com/no-emr/platform/internal/clinical"
)

var now = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func fact(id, src, typ, raw, assertion, status string, daysAgo int, data map[string]interface{}) clinical.StoredFact {
	return clinical.StoredFact{FactID: id, SourceID: src, FactType: typ, RawName: raw, Assertion: assertion, Status: status,
		Subject: "patient", TS: now.AddDate(0, 0, -daysAgo), Data: data}
}

func TestSectionStates(t *testing.T) {
	spec := SectionSpec{Key: "allergies", Title: "Allergies", FactType: "FACT_ALLERGY", Current: true, Max: 2}
	tests := []struct {
		name    string
		facts   []clinical.StoredFact
		exclude map[string]bool
		state   string
		items   int
		left    int
	}{
		{"nothing said", nil, nil, StateNotRecorded, 0, 0},
		{"stated none", []clinical.StoredFact{fact("f1", "s1", "FACT_ALLERGY", "NKDA", "absent", "", 3, nil)}, nil, StateNoneKnown, 0, 0},
		{"recorded", []clinical.StoredFact{fact("f1", "s1", "FACT_ALLERGY", "Penicillin", "present", "active", 3, map[string]interface{}{"allergen": "Penicillin"})}, nil, StateRecorded, 1, 0},
		{"resolved is not current", []clinical.StoredFact{fact("f1", "s1", "FACT_ALLERGY", "Penicillin", "present", "resolved", 3, nil)}, nil, StateNotRecorded, 0, 0},
		{"family history is not the patient's", []clinical.StoredFact{func() clinical.StoredFact {
			f := fact("f1", "s1", "FACT_ALLERGY", "Penicillin", "present", "active", 3, nil)
			f.Subject = "family"
			return f
		}()}, nil, StateNotRecorded, 0, 0},
		{"needs review wins", []clinical.StoredFact{func() clinical.StoredFact {
			f := fact("f1", "s1", "FACT_ALLERGY", "Penicilin?", "present", "active", 3, nil)
			f.NeedsReview = true
			return f
		}()}, nil, StateNeedsReview, 1, 0},
		{"confirmed by a person", []clinical.StoredFact{func() clinical.StoredFact {
			f := fact("f1", "s1", "FACT_ALLERGY", "Penicilin?", "present", "active", 3, nil)
			f.NeedsReview, f.Review = true, "confirmed"
			return f
		}()}, nil, StateRecorded, 1, 0},
		{"left out is counted, not named", []clinical.StoredFact{
			fact("f1", "s1", "FACT_ALLERGY", "Penicillin", "present", "active", 3, nil),
			fact("f2", "s1", "FACT_ALLERGY", "Latex", "present", "active", 3, nil)}, map[string]bool{"f2": true}, StateRecorded, 1, 1},
		{"over the limit", []clinical.StoredFact{
			fact("f1", "s1", "FACT_ALLERGY", "A", "present", "active", 1, nil),
			fact("f2", "s1", "FACT_ALLERGY", "B", "present", "active", 2, nil),
			fact("f3", "s1", "FACT_ALLERGY", "C", "present", "active", 3, nil)}, nil, StateRecorded, 2, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sec, left := buildSection(spec, tt.facts, now, tt.exclude)
			if sec.State != tt.state || len(sec.Items) != tt.items || left != tt.left {
				t.Errorf("state %s items %d left %d; want %s %d %d", sec.State, len(sec.Items), left, tt.state, tt.items, tt.left)
			}
			for _, it := range sec.Items {
				if tt.exclude[it.FactID] {
					t.Errorf("excluded fact %s is shown", it.FactID)
				}
			}
		})
	}
}

func TestDisagreementsSideBySide(t *testing.T) {
	spec := SectionSpec{Key: "medications", FactType: "FACT_MEDICATION", Current: true}
	facts := []clinical.StoredFact{
		fact("old", "clinic", "FACT_MEDICATION", "Metformin 500 mg twice daily", "present", "active", 30, map[string]interface{}{"drug_name_inn": "metformin", "dose_value": 500}),
		fact("new", "pharmacy", "FACT_MEDICATION", "Metformin 850 mg", "present", "active", 2, map[string]interface{}{"drug_name_inn": "Metformin", "dose_value": 850}),
		fact("same", "pharmacy2", "FACT_MEDICATION", "metformin  850 MG", "present", "active", 5, map[string]interface{}{"drug_name_inn": "metformin"}),
		fact("ended", "clinic", "FACT_MEDICATION", "Amoxicillin", "present", "active", 40, map[string]interface{}{"end_date": "2026-11-01"}),
	}
	sec, _ := buildSection(spec, facts, now, nil)
	if len(sec.Items) != 1 {
		t.Fatalf("items = %+v", sec.Items)
	}
	it := sec.Items[0]
	if it.FactID != "new" || it.Details["dose_value"] != "850" {
		t.Errorf("latest = %+v", it)
	}
	// The clinic's differently worded entry is shown beside it; the same wording is not repeated
	if len(it.AlsoRecorded) != 1 || it.AlsoRecorded[0].FactID != "old" {
		t.Errorf("also recorded = %+v", it.AlsoRecorded)
	}
}

type fakeFacts struct{ facts []clinical.StoredFact }

func (f fakeFacts) QueryFacts(_ context.Context, q clinical.FactQuery) ([]clinical.StoredFact, int, error) {
	var out []clinical.StoredFact
	for _, x := range f.facts {
		if x.FactType == q.FactTypes[0] && (q.Start == nil || !x.TS.Before(*q.Start)) {
			out = append(out, x)
		}
	}
	return out, len(out), nil
}

func TestBuildAndSources(t *testing.T) {
	facts := fakeFacts{[]clinical.StoredFact{
		fact("a", "s1", "FACT_ALLERGY", "Penicillin", "present", "active", 3, nil),
		fact("l1", "s2", "FACT_LAB", "HbA1c 7.2%", "present", "", 10, nil),
		fact("l2", "s3", "FACT_LAB", "HbA1c 6.1%", "present", "", 800, nil),
	}}
	s, err := Build(context.Background(), facts, "t", "p", DefaultTemplate, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]string{}
	for _, sec := range s.Sections {
		states[sec.Key] = sec.State
	}
	if states["allergies"] != StateRecorded || states["medications"] != StateNotRecorded || states["results"] != StateRecorded {
		t.Errorf("states = %v", states)
	}
	if src := s.Sources(); len(src) != 2 || src[0] != "s1" || src[1] != "s2" {
		t.Errorf("sources = %v (a result older than the window is not cited)", src)
	}
}
