package main

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/no-emr/platform/pkg/client"
)

type tableWriter struct {
	w    *tabwriter.Writer
	out  io.Writer
	rows int
}

func table(out io.Writer, headers ...string) *tableWriter {
	t := &tableWriter{w: tabwriter.NewWriter(out, 0, 0, 2, ' ', 0), out: out}
	fmt.Fprintln(t.w, strings.Join(headers, "\t"))
	return t
}

func (t *tableWriter) row(cells ...string) {
	for i, c := range cells {
		// Source wording is data: keep it on one line so it cannot break the table
		cells[i] = strings.Join(strings.Fields(c), " ")
	}
	fmt.Fprintln(t.w, strings.Join(cells, "\t"))
	t.rows++
}

// done prints the table, or "Nothing." when it has no rows, then a footer
func (t *tableWriter) done(footer string) error {
	if t.rows == 0 {
		fmt.Fprintln(t.out, "Nothing.")
		return nil
	}
	if err := t.w.Flush(); err != nil {
		return err
	}
	if footer != "" {
		fmt.Fprintln(t.out, footer)
	}
	return nil
}

func more(hasMore bool, n int) string {
	if !hasMore || n <= 0 {
		return ""
	}
	return fmt.Sprintf("and %d more", n)
}

func day(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02")
}

func when(t *time.Time) string {
	if t == nil {
		return ""
	}
	return day(*t)
}

func untilText(t *time.Time) string {
	if t == nil {
		return ""
	}
	return ", until " + day(*t)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func size(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// kind is a fact type for people: FACT_LAB_RESULT is "lab result"
func kind(factType string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimPrefix(factType, "FACT_")), "_", " ")
}

func number(v *float64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatFloat(*v, 'f', -1, 64)
}

// factNotes is what a reader needs beside the source wording: polarity when
// not present, the value as written, status and review state
func factNotes(f client.Fact) string {
	var notes []string
	if f.Assertion != "" && f.Assertion != "present" {
		notes = append(notes, f.Assertion)
	}
	if f.Subject != "" {
		notes = append(notes, f.Subject)
	}
	if f.Quantity != nil && f.Quantity.Value != nil {
		notes = append(notes, strings.TrimSpace(number(f.Quantity.Value)+" "+f.Quantity.Unit))
	}
	if f.Status != "" {
		notes = append(notes, f.Status)
	}
	if f.NeedsReview {
		notes = append(notes, "NEEDS REVIEW")
	}
	return strings.Join(notes, ", ")
}

// printSummary prints the visit summary as text: every section with its
// state, so "none known" and "not recorded" are never confused
func printSummary(w io.Writer, s *client.VisitSummary) {
	fmt.Fprintf(w, "Visit summary for record %s, built %s from the record's facts.\n", s.PatientID, s.GeneratedAt.Local().Format("2006-01-02 15:04"))
	fmt.Fprintln(w, "It repeats what the sources say. It is not advice.")
	for _, sec := range s.Sections {
		fmt.Fprintf(w, "\n%s\n", sec.Title)
		switch sec.State {
		case "not_recorded":
			fmt.Fprintln(w, "  Not recorded.")
		case "none_known":
			fmt.Fprintln(w, "  None known.")
		case "needs_review":
			fmt.Fprintln(w, "  Some items need review before they are relied on.")
		}
		for _, it := range sec.Items {
			printItem(w, "  - ", it)
		}
		for _, it := range sec.Absent {
			printItem(w, "  - No ", it)
		}
		if sec.More > 0 {
			fmt.Fprintf(w, "  and %d more\n", sec.More)
		}
	}
	if s.LeftOut > 0 {
		fmt.Fprintf(w, "\n%d items were left out by the owner.\n", s.LeftOut)
	}
}

func printItem(w io.Writer, prefix string, it client.SummaryItem) {
	var notes []string
	if v := strings.TrimSpace(number(it.Value) + " " + it.Unit); v != "" {
		notes = append(notes, v)
	}
	if it.Date != "" {
		notes = append(notes, it.Date)
	}
	if it.Status != "" {
		notes = append(notes, it.Status)
	}
	if it.NeedsReview {
		notes = append(notes, "NEEDS REVIEW")
	}
	line := prefix + strings.Join(strings.Fields(it.RawName), " ")
	if len(notes) > 0 {
		line += " (" + strings.Join(notes, ", ") + ")"
	}
	fmt.Fprintln(w, line)
}
