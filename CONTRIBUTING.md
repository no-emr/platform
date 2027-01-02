# Contributing to NoEMR

Thanks for contributing. Read [docs/design.md](docs/design.md) before a larger change.

## Ground rules

- **No real patient data anywhere**: not in issues, pull requests, tests,
  fixtures, prompts, examples or screenshots. Use synthetic data only.
- **PHI never appears in logs.** Log IDs, counts, latencies and tag names; never
  document text, names, phone numbers or extraction payloads.
- **No secrets.** Never commit `.env`, keys or tokens. `make check-secrets` must pass.
- **The platform stays interface-agnostic.** Intakes and integrations are
  clients in their own repositories; the platform never imports one and holds
  no channel concepts. `internal/arch_test.go` enforces this.
- **New dependencies are deliberate.** A new direct dependency goes on the list
  in `internal/arch_test.go`, with its reason and an Apache-2.0-compatible
  license in the pull request.
- **Migrations are forward-only.** Never edit an applied migration; add the next number.

## Development

```bash
scripts/dev-up.sh                    # Postgres, migrations, API, MCP server, dispatcher, local sign-in
make build && make check             # compile, fmt, vet, lint, test
make test-integration                # needs NOEMR_TEST_DATABASE_URL (a throwaway Postgres)
```

Setup, tests and troubleshooting: [docs/testing/LOCAL_TESTING.md](docs/testing/LOCAL_TESTING.md).

New packages need unit tests. Changes to `ontology/canonical-tags.md` must be
followed by `go run ./cmd/ontology gen`.

Other checks, each also a CI job:

```bash
make test-cloud        # S3, Cloud Storage and KMS against emulators in Docker
make check-deploy      # Cloud Run and ECS Terraform, production Compose
make fhir-validate     # the FHIR view against the HL7 validator (Java)
(cd sdk/python && PYTHONPATH=src python3 -m unittest discover -s tests)
(cd sdk/typescript && npm ci && npm test)
```

**Prompts, the ontology and extraction.** Run the evaluation set before and
after, with `-compare tests/eval/baseline.json`, and paste both results in the
pull request. New evaluation cases are welcome:
[tests/eval/README.md](tests/eval/README.md#contributing-a-case) says how.

## Pull requests

- One logical change per pull request; imperative, scoped commit messages
  (`clinical: add patient_fact store`).
- `make check` green.
- State what you verified and what you did not (for example, not run against
  a real model).

## Developer Certificate of Origin

Contributions are accepted under the Apache License 2.0 and the
[Developer Certificate of Origin](https://developercertificate.org/). Sign off
every commit to certify you wrote it or have the right to submit it:

```bash
git commit -s -m "clinical: add patient_fact store"
```

This adds `Signed-off-by: Your Name <you@example.com>` to the commit message.

## Building a client

Intakes and integrations (a messaging channel, an EHR or lab feed, a mobile
app) are clients in their own repositories and need no change here. They call
the API with an organization's key (`pkg/client` in Go), read and write the
record through the API or MCP, and receive events by webhook or from the bus
(`pkg/events`). Reference: [docs/api/API.md](docs/api/API.md).
Changes to this repository that only one client needs do not belong here.
