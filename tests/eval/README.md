# Extraction evaluation

Synthetic documents with known answers, to measure what the model gets right before and after a change to the prompts, ontology or model.

```bash
export CLAUDE_API_KEY=...
make eval                                  # every case
make eval ARGS="-run ^rx-"                 # cases whose name matches
make eval ARGS="-out logs/eval.json"       # also write the extracted facts
go run ./cmd/eval -list                    # check the case files; calls no model
```

Eight cases run at a time; use `-parallel` to change that.

It runs the processor's own classifier, prompts and validation in memory: no database or Kafka. Each case is one extraction call, plus a classifier call when the document type is not given. The command fails only when a case could not be scored (for example, the model call failed), not when an answer is wrong.

## Reading the result

- **facts**: expected facts that were found.
- **details**: fields, tags, polarity, status and links that were right, and links the source does not state that were left out.
- **unsafe**: a medication or allergy that was missing, invented or wrong, with no `needs_review` flag. Look at these first.

Answers vary between runs, so compare several runs before concluding that a small change helped.

## Cases

`cases/<name>/case.json` holds the expectations; the fields are documented in `internal/eval/case.go`. Images and PDFs are drawn from `source.txt` by `render.py` and committed.

To add a case, create the directory, run `python3 tests/eval/render.py <name>` if it is drawn, then `go test ./internal/eval`, which checks that a perfect answer passes.

Never base a case on a real person's document. Documents that must not be published go in `tests/eval/local`, which git ignores: `make eval ARGS="-cases tests/eval/local"`.

## Limits

The handwriting is a clean font, much easier than real handwriting: a good score here says little about real prescriptions. Voice notes are not covered, and only a few cases have links or an existing record.
