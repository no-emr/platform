package export

import (
	"bytes"
	"fmt"
	"html/template"
	"sort"
	"strings"
	"time"
)

// summary.html is a readable copy of the record's current facts, written by
// code from the facts as stored: wording as the source gave it, no judgment
var summaryTemplate = template.Must(template.New("summary").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Health record export</title>
<style>
body { font-family: system-ui, sans-serif; max-width: 52rem; margin: 2rem auto; padding: 0 1rem; color: #1a1a1a; line-height: 1.45; }
h1 { font-size: 1.5rem; } h2 { font-size: 1.15rem; margin-top: 2rem; border-bottom: 1px solid #ccc; padding-bottom: .25rem; }
table { border-collapse: collapse; width: 100%; } th, td { text-align: left; padding: .35rem .5rem; border-bottom: 1px solid #eee; vertical-align: top; }
th { font-weight: 600; } .muted { color: #666; font-size: .9rem; }
</style>
</head>
<body>
<h1>Health record export</h1>
<p class="muted">Exported {{.ExportedAt}}. {{.Count}} current facts; earlier versions and every source are in the archive's data files. Wording is as each source gave it.</p>
{{range .Sections}}
<h2>{{.Title}}</h2>
<table>
<tr><th>Date</th><th>As written</th><th>Stated as</th><th>Status</th></tr>
{{range .Facts}}<tr><td>{{.Date}}</td><td>{{.RawName}}</td><td>{{.Assertion}}</td><td>{{.Status}}</td></tr>
{{end}}</table>
{{else}}
<p>No facts recorded.</p>
{{end}}
</body>
</html>
`))

type summaryFact struct {
	Date, RawName, Assertion, Status string
	ts                               time.Time
}

type summarySection struct {
	Title string
	Facts []summaryFact
}

func renderSummary(facts []row, exportedAt time.Time) ([]byte, error) {
	superseded := map[string]bool{}
	for _, f := range facts {
		if id, ok := f["supersedes_fact_id"].(string); ok {
			superseded[id] = true
		}
	}
	byType := map[string][]summaryFact{}
	count := 0
	for _, f := range facts {
		if superseded[fmt.Sprint(f["fact_id"])] {
			continue
		}
		ts, _ := time.Parse(time.RFC3339Nano, fmt.Sprint(f["ts"]))
		sf := summaryFact{RawName: fmt.Sprint(f["raw_name"]), Assertion: text(f["assertion"]), Status: text(f["clinical_status"]), ts: ts}
		if !ts.IsZero() {
			sf.Date = ts.Format("2006-01-02")
		}
		t := fmt.Sprint(f["fact_type"])
		byType[t] = append(byType[t], sf)
		count++
	}
	types := make([]string, 0, len(byType))
	for t := range byType {
		types = append(types, t)
	}
	sort.Strings(types)
	var sections []summarySection
	for _, t := range types {
		fs := byType[t]
		sort.SliceStable(fs, func(i, j int) bool { return fs[i].ts.After(fs[j].ts) })
		sections = append(sections, summarySection{Title: sectionTitle(t), Facts: fs})
	}
	var buf bytes.Buffer
	err := summaryTemplate.Execute(&buf, map[string]interface{}{
		"ExportedAt": exportedAt.Format("2006-01-02 15:04 UTC"), "Count": count, "Sections": sections})
	if err != nil {
		return nil, fmt.Errorf("render summary: %w", err)
	}
	return buf.Bytes(), nil
}

func text(v interface{}) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

// sectionTitle turns FACT_LAB_RESULT into "Lab result"
func sectionTitle(factType string) string {
	t := strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(factType, "FACT_"), "_", " "))
	if t == "" {
		return factType
	}
	return strings.ToUpper(t[:1]) + t[1:]
}
