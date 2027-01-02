package eval

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompare(t *testing.T) {
	base := Summary{Model: "m", Cases: []Result{
		{ID: "a", Score: Score{Expected: 3, Found: 3}},
		{ID: "b", Score: Score{Expected: 2, Found: 1, Problems: []string{"missing"}}},
		{ID: "c", Score: Score{Expected: 1, Found: 1}},
		{ID: "gone", Score: Score{Expected: 1, Found: 1}},
	}}
	now := []Result{
		{ID: "a", Score: Score{Expected: 3, Found: 2, Unsafe: 1, Problems: []string{"UNSAFE missing"}}},
		{ID: "b", Score: Score{Expected: 2, Found: 2}},
		{ID: "c", Error: "model call failed"},
		{ID: "new", Score: Score{Expected: 1, Found: 1}},
	}
	var out bytes.Buffer
	c := Compare(&out, base, now)
	got := strings.Join(c.Regressions, "\n")
	for _, want := range []string{"a: passed, now fails", "a: unsafe 0 -> 1", "c: passed, now errors", "facts found 5 -> 4"} {
		if !strings.Contains(got, want) {
			t.Errorf("regressions %q lack %q", got, want)
		}
	}
	if len(c.Improved) != 1 || !strings.HasPrefix(c.Improved[0], "b:") {
		t.Errorf("improved = %v", c.Improved)
	}
	if !strings.Contains(out.String(), "not run  gone") || !strings.Contains(out.String(), "new      new") {
		t.Errorf("output = %s", out.String())
	}
	if c := Compare(&out, base, []Result{{ID: "a", Score: Score{Expected: 3, Found: 3}}}); len(c.Regressions) != 0 {
		t.Errorf("a run of a subset regressed: %v", c.Regressions)
	}
}

func TestLoadSummaryReadsBothFormats(t *testing.T) {
	dir := t.TempDir()
	full := filepath.Join(dir, "full.json")
	if err := os.WriteFile(full, []byte(`[{"id":"a","score":{"Expected":1,"Found":1},"model":"m","facts":[{"fact_type":"FACT_LAB"}]}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := LoadSummary(full)
	if err != nil || len(s.Cases) != 1 || s.Cases[0].Facts != nil || s.Model != "m" {
		t.Fatalf("full results: %+v %v", s, err)
	}
	slim := filepath.Join(dir, "slim.json")
	if err := os.WriteFile(slim, []byte(`{"model":"m","cases":[{"id":"a","score":{"Expected":1,"Found":1}}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if s, err := LoadSummary(slim); err != nil || len(s.Cases) != 1 {
		t.Fatalf("summary: %+v %v", s, err)
	}
}
