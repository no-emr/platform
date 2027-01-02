package eval

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
)

// Summary is a run's scores without the extracted facts: what is committed as
// tests/eval/baseline.json and compared against
type Summary struct {
	Model         string   `json:"model"`
	PromptVersion string   `json:"prompt_version,omitempty"`
	Cases         []Result `json:"cases"`
}

// Summarize drops each result's facts and links, keeping the scores
func Summarize(results []Result) Summary {
	s := Summary{Cases: make([]Result, len(results))}
	for i, r := range results {
		r.Facts, r.Links = nil, nil
		s.Cases[i] = r
		if s.Model == "" {
			s.Model = r.Model
		}
		if s.PromptVersion == "" {
			s.PromptVersion = r.PromptVersion
		}
	}
	sort.Slice(s.Cases, func(i, j int) bool { return s.Cases[i].ID < s.Cases[j].ID })
	return s
}

// LoadSummary reads a summary, or a full results file written with -out
func LoadSummary(path string) (Summary, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Summary{}, err
	}
	var s Summary
	if err := json.Unmarshal(data, &s); err == nil && s.Cases != nil {
		return s, nil
	}
	var results []Result
	if err := json.Unmarshal(data, &results); err != nil {
		return Summary{}, fmt.Errorf("%s: neither a summary nor a results file", path)
	}
	return Summarize(results), nil
}

// Comparison is how a run differs from a baseline
type Comparison struct {
	// Regressions: a case that passed now fails or errors, more unsafe
	// errors, or fewer expected facts found in total
	Regressions []string
	Improved    []string
}

// Compare reports per-case and total changes from base to now. Cases in only
// one of them are listed but do not count as regressions.
func Compare(w io.Writer, base Summary, now []Result) Comparison {
	var c Comparison
	before := map[string]Result{}
	for _, r := range base.Cases {
		before[r.ID] = r
	}
	var bt, nt totals
	fmt.Fprintf(w, "\ncompared with the baseline (%s, %s)\n", base.Model, base.PromptVersion)
	seen := map[string]bool{}
	for _, r := range Summarize(now).Cases {
		seen[r.ID] = true
		b, ok := before[r.ID]
		if !ok {
			fmt.Fprintf(w, "  new      %s\n", r.ID)
			continue
		}
		bt.add(b)
		nt.add(r)
		switch {
		case passed(b) && !passed(r):
			c.Regressions = append(c.Regressions, r.ID+": passed, now "+state(r))
		case !passed(b) && passed(r):
			c.Improved = append(c.Improved, r.ID+": now passes")
		}
		if r.Score.Unsafe > b.Score.Unsafe {
			c.Regressions = append(c.Regressions, fmt.Sprintf("%s: unsafe %d -> %d", r.ID, b.Score.Unsafe, r.Score.Unsafe))
		}
		if d := r.Score.Found - b.Score.Found; d != 0 {
			fmt.Fprintf(w, "  %-8s %-26s facts %d -> %d\n", sign(d), r.ID, b.Score.Found, r.Score.Found)
		}
	}
	for _, b := range base.Cases {
		if !seen[b.ID] {
			fmt.Fprintf(w, "  not run  %s\n", b.ID)
		}
	}
	if nt.found < bt.found {
		c.Regressions = append(c.Regressions, fmt.Sprintf("facts found %d -> %d", bt.found, nt.found))
	}
	fmt.Fprintf(w, "  cases passed %d -> %d, facts %d -> %d, details %d -> %d, unsafe %d -> %d\n",
		bt.passed, nt.passed, bt.found, nt.found, bt.details, nt.details, bt.unsafe, nt.unsafe)
	for _, s := range c.Improved {
		fmt.Fprintf(w, "  better   %s\n", s)
	}
	for _, s := range c.Regressions {
		fmt.Fprintf(w, "  WORSE    %s\n", s)
	}
	return c
}

type totals struct{ passed, found, details, unsafe int }

func (t *totals) add(r Result) {
	if passed(r) {
		t.passed++
	}
	t.found += r.Score.Found
	t.details += r.Score.Passed
	t.unsafe += r.Score.Unsafe
}

func passed(r Result) bool { return r.Error == "" && r.Score.OK() }

func state(r Result) string {
	if r.Error != "" {
		return "errors"
	}
	return "fails"
}

func sign(d int) string {
	if d > 0 {
		return "more"
	}
	return "fewer"
}
