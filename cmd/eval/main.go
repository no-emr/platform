// Command eval measures extraction on the synthetic documents in tests/eval.
// It sends them to the configured model (AI_PRIMARY_PROVIDER and its settings:
// CLAUDE_API_KEY, or OPENAI_BASE_URL, OPENAI_API_KEY and OPENAI_MODEL).
//
//	go run ./cmd/eval                    # every case
//	go run ./cmd/eval -run '^rx-'        # cases whose name matches
//	go run ./cmd/eval -list              # check the case files, call no model
//	go run ./cmd/eval -compare tests/eval/baseline.json -fail-on-regression
//	go run ./cmd/eval -summary-out tests/eval/baseline.json   # a new baseline
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"regexp"

	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/eval"
	"github.com/no-emr/platform/internal/processor"
	"github.com/no-emr/platform/pkg/ai"
	"github.com/no-emr/platform/pkg/config"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "eval: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	dir := flag.String("cases", "tests/eval/cases", "directory of cases")
	pattern := flag.String("run", "", "only cases whose name matches this regular expression")
	list := flag.Bool("list", false, "list the cases without calling the model")
	parallel := flag.Int("parallel", 8, "cases to extract at the same time; lower it if the API rate-limits")
	out := flag.String("out", "", "write the results, with the extracted facts, to this JSON file")
	summaryOut := flag.String("summary-out", "", "write the scores only, without facts, to this JSON file (the baseline format)")
	compare := flag.String("compare", "", "compare with a baseline or an earlier results file")
	failOnRegression := flag.Bool("fail-on-regression", false, "with -compare: exit non-zero when the run is worse than the baseline")
	flag.Parse()

	match, err := regexp.Compile(*pattern)
	if err != nil {
		return fmt.Errorf("-run: %w", err)
	}
	if os.Getenv("SERVICE_NAME") == "" {
		_ = os.Setenv("SERVICE_NAME", "eval")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ontology, err := clinical.LoadOntology(cfg.Clinical.OntologyPath)
	if err != nil {
		return fmt.Errorf("load ontology: %w", err)
	}
	all, err := eval.LoadCases(*dir, ontology)
	if err != nil {
		return err
	}
	var cases []eval.Case
	for _, c := range all {
		if match.MatchString(c.ID) {
			cases = append(cases, c)
		}
	}
	if len(cases) == 0 {
		return fmt.Errorf("no case matches %q", *pattern)
	}
	if *list {
		for _, c := range cases {
			fmt.Printf("%-26s %s\n", c.ID, c.About)
		}
		fmt.Printf("%d cases\n", len(cases))
		return nil
	}

	prompts, err := processor.LoadPromptLibrary(cfg.Clinical.PromptsDir, ontology)
	if err != nil {
		return fmt.Errorf("load prompts: %w", err)
	}
	provider, err := ai.FromConfig(cfg.AI)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	runner := eval.NewRunner(provider, ontology, prompts)
	results := runner.RunAll(ctx, cases, *parallel, func(r eval.Result) { eval.WriteCase(os.Stdout, r) })
	errored := eval.WriteTotals(os.Stdout, results)

	if *out != "" {
		data, err := json.MarshalIndent(results, "", "  ")
		if err != nil {
			return fmt.Errorf("encode results: %w", err)
		}
		if err := os.WriteFile(*out, data, 0o600); err != nil {
			return fmt.Errorf("write results: %w", err)
		}
	}
	if *summaryOut != "" {
		data, err := json.MarshalIndent(eval.Summarize(results), "", "  ")
		if err != nil {
			return fmt.Errorf("encode summary: %w", err)
		}
		if err := os.WriteFile(*summaryOut, append(data, '\n'), 0o644); err != nil {
			return fmt.Errorf("write summary: %w", err)
		}
	}
	if *compare != "" {
		base, err := eval.LoadSummary(*compare)
		if err != nil {
			return fmt.Errorf("-compare: %w", err)
		}
		if c := eval.Compare(os.Stdout, base, results); *failOnRegression && len(c.Regressions) > 0 {
			return fmt.Errorf("%d regressions against %s", len(c.Regressions), *compare)
		}
	}
	if errored > 0 || len(results) < len(cases) {
		return fmt.Errorf("%d cases could not be scored, %d not run", errored, len(cases)-len(results))
	}
	return nil
}
