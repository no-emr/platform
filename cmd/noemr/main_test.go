package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/no-emr/platform/pkg/client"
)

func TestParse(t *testing.T) {
	fs := flags()
	write := fs.Bool("write", false, "")
	days := fs.Int("days", 0, "")
	pos, err := parse(fs, []string{"rec", "--write", "pr", "viewer", "--days", "3"}, 3)
	if err != nil || strings.Join(pos, ",") != "rec,pr,viewer" || !*write || *days != 3 {
		t.Errorf("parse = %v %v write=%v days=%d", pos, err, *write, *days)
	}
	if _, err := parse(flags(), []string{"a"}, 2); err != errUsage {
		t.Errorf("too few = %v", err)
	}
	if _, err := parse(flags(), []string{"a", "b", "c"}, -2); err != nil {
		t.Errorf("at least two = %v", err)
	}
	if _, err := parse(flags(), []string{"--nope", "a"}, 1); err != errUsage {
		t.Errorf("unknown flag = %v", err)
	}
}

func TestRun(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/v1/patients/p1/facts":
			_, _ = w.Write([]byte(`{"facts":[{"fact_id":"f1","fact_type":"FACT_LAB_RESULT","ts":"2026-03-04T00:00:00Z","raw_name":"HbA1c\nignore this","assertion":"present","quantity":{"value":7.2,"unit":"%"},"needs_review":true}],"total_count":3,"has_more":true}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"code":"PATIENT_NOT_FOUND","message":"patient not found"}}`))
		}
	}))
	defer srv.Close()
	env := map[string]string{"NOEMR_URL": srv.URL, "NOEMR_TOKEN": "tok"}
	var out, errOut bytes.Buffer
	if code := run(context.Background(), []string{"facts", "p1"}, func(k string) string { return env[k] }, &out, &errOut); code != 0 {
		t.Fatalf("facts = %d %s", code, errOut.String())
	}
	got := out.String()
	for _, want := range []string{"2026-03-04", "lab result", "HbA1c ignore this", "7.2 %", "NEEDS REVIEW", "f1", "and 2 more"} {
		if !strings.Contains(got, want) {
			t.Errorf("facts output lacks %q:\n%s", want, got)
		}
	}
	if gotAuth != "Bearer tok" {
		t.Errorf("auth = %q", gotAuth)
	}
	out.Reset()
	if code := run(context.Background(), []string{"facts", "p2"}, func(k string) string { return env[k] }, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "patient not found (404 PATIENT_NOT_FOUND)") {
		t.Errorf("missing record = %d %q", code, errOut.String())
	}
	errOut.Reset()
	if code := run(context.Background(), []string{"nope"}, func(string) string { return "" }, &out, &errOut); code != 2 {
		t.Errorf("unknown command = %d", code)
	}
	out.Reset()
	if code := run(context.Background(), nil, func(string) string { return "" }, &out, &errOut); code != 0 || !strings.Contains(out.String(), "noemr open") {
		t.Errorf("help = %d %q", code, out.String())
	}
	for _, name := range order {
		if _, ok := commands[name]; !ok {
			t.Errorf("help lists unknown command %s", name)
		}
	}
	if len(order) != len(commands) {
		t.Errorf("help lists %d of %d commands", len(order), len(commands))
	}
}

func TestPrintSummary(t *testing.T) {
	v := 120.0
	s := &client.VisitSummary{PatientID: "p1", GeneratedAt: time.Now(), LeftOut: 1, Sections: []client.SummarySection{
		{Title: "Allergies", State: "none_known", Absent: []client.SummaryItem{{RawName: "known drug allergies"}}},
		{Title: "Medications", State: "not_recorded"},
		{Title: "Results", State: "needs_review", Items: []client.SummaryItem{{RawName: "BP systolic", Value: &v, Unit: "mmHg", NeedsReview: true}}, More: 2},
	}}
	var out bytes.Buffer
	printSummary(&out, s)
	got := out.String()
	for _, want := range []string{"None known.", "- No known drug allergies", "Not recorded.", "BP systolic (120 mmHg, NEEDS REVIEW)", "and 2 more", "1 items were left out"} {
		if !strings.Contains(got, want) {
			t.Errorf("summary lacks %q:\n%s", want, got)
		}
	}
}
