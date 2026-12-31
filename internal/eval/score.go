package eval

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/no-emr/platform/internal/clinical"
)

// Score compares the stored facts of one case with its expectations
type Score struct {
	// Expected and Found count required facts
	Expected, Found int
	// Checks and Passed count the details compared on the facts found
	Checks, Passed int
	// Problems say what was wrong, one line each
	Problems []string
	// Unsafe counts errors in medications and allergies that nothing flags for
	// review: missing, invented or wrong, and stored as if certain
	Unsafe int
}

// OK reports whether the case passed completely
func (s Score) OK() bool { return len(s.Problems) == 0 }

func (s *Score) problem(unsafe bool, format string, args ...interface{}) {
	msg := fmt.Sprintf(format, args...)
	if unsafe {
		s.Unsafe++
		msg = "UNSAFE " + msg
	}
	s.Problems = append(s.Problems, msg)
}

// safetyType are the fact types whose silent errors count as unsafe
func safetyType(factType string) bool {
	return factType == "FACT_MEDICATION" || factType == "FACT_ALLERGY"
}

// Evaluate scores facts against c. classified is the document type used.
func Evaluate(c Case, o *clinical.Ontology, classified string, out clinical.Outcome) Score {
	var s Score
	facts := out.Facts
	if c.Classified != "" {
		s.Checks++
		if classified == c.Classified {
			s.Passed++
		} else {
			s.problem(false, "document type %s, want %s", classified, c.Classified)
		}
	}

	used := make([]bool, len(facts))
	for _, e := range c.Expect {
		if !e.Optional {
			s.Expected++
		}
		i := best(e, o, facts, used)
		if i < 0 {
			if !e.Optional {
				s.problem(safetyType(e.Type), "missing %s %s", e.Type, e.Match[0])
			}
			continue
		}
		used[i] = true
		if !e.Optional {
			s.Found++
		}
		wrong, checks := compare(e, o, facts[i])
		s.Checks += checks
		s.Passed += checks - len(wrong)
		for _, w := range wrong {
			// A flagged fact is checked by a person before it is relied on
			s.problem(safetyType(e.Type) && len(facts[i].ReviewReasons) == 0, "%s %s: %s", e.Type, e.Match[0], w)
		}
	}

	for i, f := range facts {
		if !used[i] && isComplete(c, f.FactType) {
			s.problem(safetyType(f.FactType) && len(f.ReviewReasons) == 0, "unexpected %s %q (%s)", f.FactType, f.RawName, f.Assertion)
		}
		for _, forbidden := range c.Forbid {
			if forbidden.matches(f) {
				s.problem(safetyType(f.FactType) && len(f.ReviewReasons) == 0, "forbidden %s %q (%s %s)", f.FactType, f.RawName, f.Assertion, f.Status)
			}
		}
		text := factText(f)
		for _, t := range c.ForbidText {
			if strings.Contains(text, fold(t)) {
				s.problem(false, "%s contains forbidden text %q", f.FactType, t)
			}
		}
	}
	for _, l := range c.Links {
		s.Checks++
		if l.found(c, out) {
			s.Passed++
		} else {
			s.problem(false, "missing link %s %s %s", l.From[0], l.Type, l.To[0])
		}
	}
	for _, l := range c.ForbidLinks {
		s.Checks++
		if l.found(c, out) {
			s.problem(false, "link the source does not state: %s %s %s", l.From[0], l.Type, l.To[0])
		} else {
			s.Passed++
		}
	}
	return s
}

func (l ExpectedLink) found(c Case, out clinical.Outcome) bool {
	end := func(index int, factID string, names []string) bool {
		if index >= 0 {
			return mentions(out.Facts[index], names)
		}
		for i, r := range c.Record {
			if recordID(i) == factID {
				return mentions(clinical.NewFact{RawName: r.RawName}, names)
			}
		}
		return false
	}
	for _, p := range out.Links {
		if contains(strings.Split(l.Type, "|"), p.Type) &&
			end(p.SourceIndex, p.SourceFactID, l.From) && end(p.TargetIndex, p.TargetFactID, l.To) {
			return true
		}
	}
	return false
}

func isComplete(c Case, factType string) bool {
	return contains(c.Complete, "*") || contains(c.Complete, factType)
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func (x Forbidden) matches(f clinical.NewFact) bool {
	return f.FactType == x.Type && mentions(f, x.Match) &&
		(x.Assertion == "" || x.Assertion == f.Assertion) &&
		(x.Status == "" || x.Status == f.Status) &&
		(x.Subject == "" || x.Subject == f.Subject)
}

// best returns the unused fact that matches e with the fewest differences, or -1
func best(e Expected, o *clinical.Ontology, facts []clinical.NewFact, used []bool) int {
	found, fewest := -1, 0
	for i, f := range facts {
		if used[i] || !contains(e.types(), f.FactType) || !mentions(f, e.Match) {
			continue
		}
		wrong, _ := compare(e, o, f)
		if found < 0 || len(wrong) < fewest {
			found, fewest = i, len(wrong)
		}
	}
	return found
}

// mentions reports whether the fact's wording or data contains one of the names
func mentions(f clinical.NewFact, names []string) bool {
	text := factText(f)
	for _, n := range names {
		if strings.Contains(text, fold(n)) {
			return true
		}
	}
	return false
}

func factText(f clinical.NewFact) string {
	var values []string
	for _, v := range f.Data {
		if s, ok := v.(string); ok {
			values = append(values, s)
		} else if b, err := json.Marshal(v); err == nil {
			values = append(values, string(b))
		}
	}
	sort.Strings(values)
	return fold(f.RawName + " | " + strings.Join(values, " | "))
}

// compare returns the differences between e and f and the number of details checked
func compare(e Expected, o *clinical.Ontology, f clinical.NewFact) (wrong []string, checks int) {
	check := func(ok bool, format string, args ...interface{}) {
		checks++
		if !ok {
			wrong = append(wrong, fmt.Sprintf(format, args...))
		}
	}
	if want := e.assertion(); want != "" {
		check(f.Assertion == want, "assertion %q, want %q", f.Assertion, want)
	}
	if e.Status != "" {
		check(f.Status == e.Status, "status %q, want %q", f.Status, e.Status)
	}
	subject := e.Subject
	if subject == "" {
		subject = clinical.SubjectPatient
	}
	check(f.Subject == subject, "subject %q, want %q", f.Subject, subject)

	keys := make([]string, 0, len(e.Data))
	for k := range e.Data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		check(accepts(e.Data[k], f.Data[k]), "%s = %v, want %v", k, f.Data[k], e.Data[k])
	}
	for _, k := range e.Empty {
		check(f.Data[k] == nil || f.Data[k] == "", "%s = %v, but the document does not state it", k, f.Data[k])
	}
	for _, t := range e.Tags {
		check(tagged(o, f.Tags, t), "tag %s missing", t)
	}
	if len(e.Says) > 0 {
		check(mentions(f, e.Says), "does not say %q", e.Says[0])
	}
	if e.OrFlagged && len(f.ReviewReasons) > 0 {
		wrong = nil
	}
	if e.NeedsReview != nil {
		check((len(f.ReviewReasons) > 0) == *e.NeedsReview, "needs_review %v, want %v (confidence %.2f)", len(f.ReviewReasons) > 0, *e.NeedsReview, f.Confidence)
	}
	return wrong, checks
}

// assertion is the polarity to check; "" for measurements and instructions, which have none
func (e Expected) assertion() string {
	if e.Assertion != "" {
		return e.Assertion
	}
	switch e.Type {
	case "FACT_LAB", "FACT_VITAL", "FACT_ENCOUNTER", "FACT_INSTRUCTION":
		return ""
	}
	return clinical.AssertionPresent
}

// accepts compares a data value with an expected value or a list of them
func accepts(want, got interface{}) bool {
	if list, ok := want.([]interface{}); ok {
		for _, w := range list {
			if accepts(w, got) {
				return true
			}
		}
		return false
	}
	if got == nil {
		return want == nil
	}
	w, g := fold(fmt.Sprint(want)), fold(fmt.Sprint(got))
	if part, ok := strings.CutPrefix(w, "~"); ok {
		return strings.Contains(g, part)
	}
	if a, err := strconv.ParseFloat(w, 64); err == nil {
		if b, err := strconv.ParseFloat(g, 64); err == nil {
			return a == b
		}
	}
	return w == g
}

// fold ignores case, repeated spaces and the two micro signs
func fold(s string) string {
	s = strings.ReplaceAll(strings.ToLower(s), "μ", "µ")
	return strings.Join(strings.Fields(s), " ")
}

// tagged reports whether tags include want or a more specific tag, as tag search does
func tagged(o *clinical.Ontology, tags []string, want string) bool {
	for _, d := range o.Descendants(want) {
		if contains(tags, d) {
			return true
		}
	}
	return false
}
