<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/noemr-banner-dark.svg">
  <img src="docs/assets/noemr-banner-light.svg" alt="NoEMR: clinical facts from any source, extracted into an AI-native canonical record the person owns. A handwritten note becomes four tagged facts in Alice's record." width="100%">
</picture>

**The open engine for patient-owned health records.**

NoEMR extracts clinical facts from text notes, photos and PDFs into one AI-native canonical record that the person owns.

[![CI](https://github.com/no-emr/platform/actions/workflows/ci.yaml/badge.svg)](https://github.com/no-emr/platform/actions/workflows/ci.yaml)
[![License](https://img.shields.io/badge/license-Apache--2.0-2563eb)](LICENSE)
[![Go](https://img.shields.io/badge/go-1.24-0891b2)](go.mod)
[![MCP](https://img.shields.io/badge/agents-MCP-059669)](docs/mcp/TOOLS.md)
[![Not a medical device](https://img.shields.io/badge/not_a-medical_device-dc2626)](#medical-disclaimer)

[Why "NoEMR"?](#why-noemr) · [Quick start](#quick-start) · [How it works](#how-it-works) · [Build with it](#build-with-it) · [Design](docs/design.md) · [MCP tools](docs/mcp/TOOLS.md) · [API](docs/api/API.md) · [Status](#project-status) · [Repository layout](#repository-layout)

</div>

- **Any source in.** Text notes, photos of prescriptions, PDF reports and FHIR bundles become clinical facts: medications, conditions, labs and allergies.
- **Canonical.** Every fact has the same shape: what it is, whether it is present, absent or possible, when it was true, and a tag for its meaning from one shared ontology.
- **AI-native.** Agents read and write the record over MCP. Every fact keeps the original wording and points to its document, so an answer can be checked.
- **Owned by the person.** They grant, share, export and delete the record, and see who read it.

## Why "NoEMR"?

An EMR (electronic medical record) is a hospital's or clinic's record of its patients. It is built to run care there: orders, notes, scheduling and billing. Your own history ends up split across every one that ever treated you.

NoEMR starts from the person instead. It is one record, held for you, made from whatever you have: a photo, a PDF, a lab result, a hospital export. Every fact keeps its source, and you decide which people and which AI can read it.

| | EMR | NoEMR |
|---|---|---|
| **Whose record it is** | The hospital's or clinic's | The person's |
| **What it covers** | Mostly care there and at connected organizations | Whatever the person brings, from anywhere |
| **Built for** | Running care | Knowing, asking, sharing and leaving |
| **To add something** | Fit it into forms and codes | Bring it as it is |
| **Who grants access** | The organization | The person |

Hospitals will keep their EMRs. Your health history should not depend on one.

## Quick start

You need Docker, Go 1.24 and `jq`. Everything runs on your machine.

```bash
git clone https://github.com/no-emr/platform.git && cd platform
scripts/dev-up.sh                                     # start the platform
scripts/bootstrap-clinic.sh                           # create a demo record
source .dev/current && source .dev/clinic.env         # load its settings (in each new terminal)

curl -s "$NOEMR_API_URL/v1/patients/$NOEMR_PATIENT_ID/summary" -H "Authorization: Bearer $NOEMR_API_KEY" | jq
```

That is the whole platform running: API, MCP server, events, and a demo record with a few facts.

### Own a record

Sign in as yourself, start your record, and decide who sees it. Locally, any name signs in.

```bash
export NOEMR_TOKEN=$(curl -s "$NOEMR_SIGNIN_URL/token?name=alice")   # sign in as alice
bin/noemr start                                                       # alice's own record
REC=$(bin/noemr records | awk 'NR==2{print $1}')

BOB=$(NOEMR_TOKEN=$(curl -s "$NOEMR_SIGNIN_URL/token?name=bob") bin/noemr me)
bin/noemr grant --days 30 $REC $BOB viewer           # let bob read it for 30 days
bin/noemr share $REC                                 # a fixed copy behind a link
bin/noemr export $REC my-record.zip                  # take everything with you
bin/noemr log $REC                                   # who read what: the share and the export
```

### Turn a document into facts

Needs a Claude API key (or [another model](#models)). In a second terminal:

```bash
export CLAUDE_API_KEY=sk-ant-...
make run-processor
```

Back in the first, upload the [sample prescription](tests/eval/cases/record-kidney-nsaid/document.png), a made-up document, and read the facts once the processor logs `document processed`:

```bash
SOURCE_ID=$(curl -sS -X POST "$NOEMR_API_URL/v1/patients/$NOEMR_PATIENT_ID/documents" \
  -H "Authorization: Bearer $NOEMR_API_KEY" -F file=@tests/eval/cases/record-kidney-nsaid/document.png | jq -r .source_id)

curl -sS "$NOEMR_API_URL/v1/patients/$NOEMR_PATIENT_ID/documents/$SOURCE_ID" -H "Authorization: Bearer $NOEMR_API_KEY" | jq
```

> [!WARNING]
> The document is sent to the configured model provider. Do not upload a real patient's document unless you are allowed to.

### Stop

```bash
scripts/dev-up.sh down      # stop; keeps the data
scripts/dev-up.sh reset     # stop and DELETE the local database
```

## How it works

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/architecture-dark.svg">
    <img alt="NoEMR architecture. AI agents over MCP, systems over REST, and documents through AI extraction all pass one envelope check for polarity, units, time, provenance and safety. They are stored as canonical facts, tagged with a shared ontology and linked into a patient graph in PostgreSQL. Agents read them over MCP, apps over REST, and automations through webhooks or the events topic." src="docs/assets/architecture-light.svg" width="100%">
  </picture>
</p>

Every source passes the same check, becomes the same kind of fact, and lands in one record per person. The person decides who can read it; every read is logged. **[The design](docs/design.md)** explains ownership, grants, sharing, export, the fact model, tags and security.

### The canonical fact

An allergy, a lab result, a diagnosis and a prescription are all the same thing: a **fact**. Learn one shape and you can read the whole record.

```json
{
  "fact_type": "FACT_LAB",
  "raw_name": "Sr. Creatinine 1.5 mg/dL",
  "assertion": "present",
  "quantity": {"value": 1.5, "unit": "mg/dL", "value_normalized": 132.63, "unit_normalized": "umol/L"},
  "tags": ["FACT_LAB", "LAB_RENAL_FUNCTION", "ORGAN_RENAL"],
  "ts": "2026-09-01T00:00:00Z", "ts_source": "stated",
  "confidence": 0.97, "source_id": "..."
}
```

| Field | What it guarantees |
|---|---|
| `raw_name`, `source_id` | The source's own words, and a pointer to the original |
| `assertion` | Present, absent, possible or unknown. "No chest pain" never becomes chest pain |
| `quantity` | The value as written, plus a normalized value computed in code, never by a model |
| `tags` | Meaning, from the shared ontology |
| `ts`, `ts_source` | When it was true, and where that date came from |
| `confidence` | How sure the writer was |

Facts are append-only: a correction is a new fact, so the history is always there. Why it works this way is in the [design](docs/design.md#5-the-fact-model); every rule is in the [fact envelope](docs/data-model/ENVELOPE.md).

## Build with it

Every route writes the same canonical facts, under the same rules.

| Interface | Use it to | Reference |
|---|---|---|
| **MCP** | Let agents read summaries and timelines, search facts, walk the graph, record and correct | [MCP tools](docs/mcp/TOOLS.md) |
| **REST** | Write structured facts, upload documents, correct facts and links, read the record and its originals | [API](docs/api/API.md), [OpenAPI](docs/api/openapi.json) |
| **Events** | Hear about processed documents, fact and link changes, reviews, removals, grants, shares and deletion by signed webhook or the events topic | [API](docs/api/API.md) |
| **Clients** | Call the API, verify webhooks and open share links from Go, Python or TypeScript | [Go](docs/api/API.md#go-client), [Python](sdk/python), [TypeScript](sdk/typescript) |
| **Apps** | Sign people in, pick the credential for each part of an app, and build patient apps, clinic intakes, chat channels and agents | [Building an app](docs/build-an-app.md) |
| **Command line** | Start, read, grant, share, export and delete a record from a terminal | [noemr](docs/cli.md) |

Install a client:

```bash
go get github.com/no-emr/platform/pkg/client
pip install ./sdk/python          # noemr; add [shares] to open share links
npm install ./sdk/typescript      # @no-emr/platform
```

The three clients verify webhooks and open share links against the same test vectors.

What you can build on it:

- **A personal or family health record**, with one record per person.
- **An AI agent** that reads a history, cites its sources and writes back through MCP.
- **A document intake**, such as a messaging bot, mobile app or scanner. Upload a document, get an event when it is done, then fetch a plain-text summary to send back.
- **A lab, pharmacy or EHR integration** that sends structured facts and listens for changes.

More ideas: [what you can build](docs/design.md#12-what-you-can-build).

## Running it locally

`scripts/dev-up.sh` starts PostgreSQL in Docker, applies the migrations, and runs the API (`:8086`), the MCP server (`:8085`), the dispatcher (events, webhooks, deletion) and a sign-in issuer for development only (`:8087`). Logs go to `logs/`. Running it again starts whatever is stopped and keeps your data. It writes local keys and settings to `.dev/`, which git ignores. Do not delete `.dev/env` while you keep the database: it holds the encryption key.

**Connect an AI agent** over MCP, with the demo record's key:

```bash
claude mcp add --transport http noemr $NOEMR_MCP_URL --header "Authorization: Bearer $NOEMR_API_KEY"
```

**Add a fact as the owner** (a structured write; no model involved):

```bash
curl -sS -X POST "$NOEMR_API_URL/v1/patients/$REC/facts" -H "Authorization: Bearer $NOEMR_TOKEN" \
  -H 'Content-Type: application/json' -d '{"facts":[{"fact_type":"FACT_ALLERGY","raw_name":"Penicillin - rash",
  "assertion":"present","status":"active","data":{"allergen":"Penicillin","reaction":"rash"},"tags":["FACT_ALLERGY"],"confidence":1}]}' | jq -c .
bin/noemr summary $REC
```

**Delete a record.** `bin/noemr delete --yes $REC` locks it at once; it is erased after the window (72 hours locally) unless `bin/noemr cancel-delete $REC` runs first. Each person owns at most one record: to try again, sign in under another name.

**Sign-in.** The local issuer signs in any name for an hour (`$NOEMR_SIGNIN_URL/token?name=...`). It refuses to run unless `ENVIRONMENT=local` and listens on `127.0.0.1` only. A real host lists its OpenID Connect providers in `NOEMR_OIDC_ISSUERS` ([sign-in](docs/deploy/SIGN_IN.md)).

**Demo records.** `scripts/bootstrap-clinic.sh` reuses the demo record and does not add its facts twice. `--new` creates another and points `.dev/clinic.env` at it; run the `source` line again afterwards. `--org-type clinic` creates a provider that holds many patients.

<a id="models"></a>**Models.** The processor uses Claude by default. Any OpenAI-compatible server works instead (OpenAI, Ollama, vLLM): set `AI_PRIMARY_PROVIDER=openai`, `OPENAI_MODEL`, and if needed `OPENAI_BASE_URL` and `OPENAI_API_KEY`. The evaluation set has been run only with Claude.

**Containers.** `docker compose --profile services up` runs the same services as images instead of local programs.

**Tests.** `make build && make check` compiles, formats, vets, lints and runs the unit tests. The integration tests need a throwaway PostgreSQL: `NOEMR_TEST_DATABASE_URL=... make test-integration`.

More: [local testing](docs/testing/LOCAL_TESTING.md), [the command line](docs/cli.md), [contributing](CONTRIBUTING.md).

## Deploying it

[deploy/](deploy/README.md) has three deployments, each set up by Terraform or Compose and one script. Google Cloud Run uses managed services billed by use: Cloud Run services that scale to zero, Cloud SQL, Cloud KMS and Cloud Storage. AWS runs ECS Fargate behind a load balancer, with RDS, AWS KMS and S3. Docker Compose runs on one host, with Caddy for TLS and optionally PostgreSQL on the same host. From v0.2.0, each release tag publishes images to `ghcr.io/no-emr/platform-<service>`; until then, build them from the Dockerfiles in `cmd/`. Sign-in on a real host: [SIGN_IN.md](docs/deploy/SIGN_IN.md).

## Project status

Early release: the core of a patient-owned record works end to end today. The [design](docs/design.md) describes where it is going.

**Works today**

| Area | What you get |
|---|---|
| Record | Facts with full history and original wording, tags and links, encryption of documents, identifiers and fact details |
| Intake | Photos, PDFs, voice notes (with a transcription server), FHIR R4 bundles and HL7 v2 messages to facts, through one pipeline; sender labels, an inbox for unknown senders, a wrong-person check, reviews |
| Ownership | Sign-in (OpenID Connect), grants, custodians and claiming, an access log, visit summaries, share links with a browser viewer, export, import, deletion |
| Interfaces | REST API with OpenAPI, MCP server, events and webhooks, Go, Python and TypeScript clients, `noemr` command line, a FHIR R4 view |
| Running it | PostgreSQL only (message bus included; Kafka optional), Claude or any OpenAI-compatible model, originals on disk, S3 or Cloud Storage, keys local or in AWS KMS or Cloud KMS |
| Deploying | Google Cloud Run and AWS ECS with Terraform, Docker Compose for one host ([deploy](deploy/README.md)) |

**Good places to contribute**

Azure Blob Storage and Key Vault · Apple Health and C-CDA readers · more HL7 v2 segments · inviting a grantee by email · handing a child's record over at adulthood · channel apps built on the API (see [examples](examples/))

**Know before you rely on it**

- Extraction accuracy on real documents is not measured; 31 made-up documents catch regressions.
- Tag-to-code mappings (ICD-11, ATC, LOINC) are unverified.
- The FHIR R4 view is checked with the HL7 validator against base R4 only, not against the International Patient Summary or other profiles.
- With `VAULT_PROVIDER=local` the master key is a setting: mount it from a secret manager (`VAULT_LOCAL_KEK_FILE`) or hold it in AWS KMS or Cloud KMS instead ([encryption](docs/security/ENCRYPTION.md#5-the-key-encryption-key)).
- The Cloud Run deployment has been run in a live Google Cloud project: deploy, migrations, document processing, waking, and sign-in with Identity Platform and a service account. The ECS deployment is checked in CI (Terraform validation, and a plan against LocalStack) but has not been run in a live AWS account.

## Repository layout

```text
cmd/                 programs: api, processor, mcp-server, dispatcher, migrate, bus, ontology, eval, noemr, dev-signin
internal/            business logic: clinical, ingest, processor, api, mcp, tenant, outbox, webhook, eval
pkg/                 Go packages; client and events are the public ones
ontology/            canonical-tags.md (edit this) and tags.json (generated)
prompts/             extraction: one prompt per document type, with examples; tagging: structured records
migrations/          database schema, forward-only SQL
scripts/             local start, demo data, checks
deploy/              Google Cloud Run and AWS ECS (Terraform), Compose for one host
sdk/                 Python and TypeScript clients
examples/            apps built on the API
tests/integration/   tests against PostgreSQL
tests/eval/          made-up documents with known answers
docs/                reference documentation
```

Apps and integrations live in their own repositories and use the public interfaces. A test fails if the platform imports one.

## Documentation

| | |
|---|---|
| [Design](docs/design.md) | What the platform does and why: start here |
| [API](docs/api/API.md) | REST endpoints, events, webhooks, Go client |
| [MCP tools](docs/mcp/TOOLS.md) | Tools for AI agents |
| [Command line](docs/cli.md) | The `noemr` command |
| [Fact envelope](docs/data-model/ENVELOPE.md) | The rules every fact obeys |
| [Encryption](docs/security/ENCRYPTION.md) | Keys, tenant separation, adding a KMS |
| [Contributing](CONTRIBUTING.md) · [Security](SECURITY.md) | Working on NoEMR, reporting vulnerabilities |

## Contributing

Issues and pull requests are welcome.

- Sign off commits under the [Developer Certificate of Origin](https://developercertificate.org/): `git commit -s`.
- Start with an issue before changing the fact envelope, tags, grants, sharing or export format. Other people's records and clients depend on them.
- Never include real patient data in issues, tests, prompts, examples or screenshots.
- Report vulnerabilities privately: see [SECURITY.md](SECURITY.md).

Setup and rules: [CONTRIBUTING.md](CONTRIBUTING.md).

## Medical disclaimer

NoEMR is software for storing and structuring health information. It is **not a medical device** and has not been cleared or approved by the FDA, notified bodies under the EU MDR, CDSCO or any other regulator. It does not diagnose, treat or recommend treatment.

- Extracted facts come from AI models and can be wrong, incomplete or attributed to the wrong item. A clinician must review them before they inform any clinical decision. Facts marked `needs_review` (allergies, high-alert medications, safety labs, pregnancy status) must not be relied on until reviewed.
- NoEMR does not check drug interactions, contraindications or doses. Apps that do bring their own clinical knowledge and are responsible for it.
- Tag-to-code mappings (ATC, ICD-11, LOINC) are unverified and must not be used for statutory or billing reporting.
- Whoever deploys NoEMR is responsible for regulatory classification in their jurisdiction, data protection compliance (HIPAA, GDPR, DPDP and others), agreements with model providers and with whoever builds clients on it, and clinical safety.

The software is provided "as is", without warranty of any kind; see [LICENSE](LICENSE).

## License

Copyright 2026 Kartha Health. [Apache License 2.0](LICENSE). Third-party notices are in [NOTICE](NOTICE).
