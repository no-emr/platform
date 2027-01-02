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

## Comparing with the baseline

`baseline.json` holds the scores of the last accepted run: cases, facts found, details right and unsafe errors for each case. It holds no extracted facts. Compare a change against it:

```bash
make eval ARGS="-compare tests/eval/baseline.json"                       # what changed
make eval ARGS="-compare tests/eval/baseline.json -fail-on-regression"   # exit 1 if worse
```

A run is worse when a case that passed now fails or errors, a case has more unsafe errors, or fewer expected facts are found in total. A case that is new, or in the baseline but not run, is listed and does not count. The [Eval workflow](../../.github/workflows/eval.yaml) does the same in CI when a maintainer starts it, or adds the `eval` label to a pull request.

When a change is accepted and it moves the scores, write a new baseline in the same pull request: `make eval ARGS="-summary-out tests/eval/baseline.json"`. Models vary between runs, so run twice and keep the lower result.

It runs the processor's own classifier, prompts and validation in memory: no database or Kafka. Each case is one extraction call, plus a classifier call when the document type is not given. The command fails only when a case could not be scored (for example, the model call failed), not when an answer is wrong.

## Reading the result

- **facts**: expected facts that were found.
- **details**: fields, tags, polarity, status and links that were right, and links the source does not state that were left out.
- **unsafe**: a medication or allergy that was missing, invented or wrong, with no `needs_review` flag. Look at these first.

Answers vary between runs, so compare several runs before concluding that a small change helped.

## Cases

`cases/<name>/case.json` holds the expectations; the fields are documented in `internal/eval/case.go`. Images and PDFs are drawn from `source.txt` by `render.py` and committed.

## Contributing a case

Good cases are documents the set does not cover yet: a layout, a language, a kind of report, a way of writing a dose. Each case is one document and what a careful reader would take from it.

1. Create `cases/<name>/` with the document (`source.txt` to draw it, or a `.txt`, `.json`, `.hl7` file) and `case.json`. Name it by kind: `rx-` prescriptions, `lab-` lab reports, `note-` clinical notes, `message-` messages from a person, `record-` cases with an existing record, `fhir-` bundles.
2. In `case.json`, list only what the document states. Each expected fact has its type, the words that identify it, and the details that matter (dose, value, polarity, status). List what must not be stored under `forbid`, for example a drug the note says was stopped. The fields are documented in `internal/eval/case.go`.
3. If the document is drawn, run `python3 tests/eval/render.py <name>`, and commit the image or PDF.
4. Run `go test ./internal/eval`. It checks that the case file is valid and that a perfect answer passes.
5. Run the case against a model (`make eval ARGS="-run ^<name>$"`) and say in the pull request how it did. A new case that fails is useful: it shows a gap.

Everything in a case is made up: names, dates, identifiers, clinics. Never start from a real person's document, even with the name removed.

Never base a case on a real person's document. Documents that must not be published go in `tests/eval/local`, which git ignores: `make eval ARGS="-cases tests/eval/local"`.

## Limits

The handwriting is a clean font, much easier than real handwriting: a good score here says little about real prescriptions. Voice notes are not covered (transcription happens before extraction, outside this set), HL7 v2 messages are read by code and tested in `internal/hl7v2`, and only a few cases have links or an existing record.
