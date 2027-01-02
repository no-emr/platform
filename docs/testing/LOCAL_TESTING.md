# Local development and testing

Everything runs on a laptop with Docker and Go 1.24. Nothing here needs a cloud account. Document extraction needs a Claude API key; the store, API, MCP server and tests do not.

## 1. Start the stack

```bash
scripts/dev-up.sh              # Postgres (Docker) + migrations + bus + API + MCP server + dispatcher
DEV_BUS=kafka scripts/dev-up.sh  # the same with the optional Kafka broker as the bus
scripts/bootstrap-clinic.sh    # a demo personal record, its patient and a small linked history
source .dev/current            # the same settings in your shell
```

| What | Where |
|---|---|
| Platform API | http://localhost:8086 (`logs/api.log`) |
| MCP server | http://localhost:8085/mcp (`logs/mcp-server.log`) |
| Dispatcher (events, webhooks) | no port (`logs/dispatcher.log`) |
| Sign-in issuer (local development only) | http://localhost:8087 (`logs/dev-signin.log`); `curl -s "$NOEMR_SIGNIN_URL/token?name=alice"` returns a one-hour token for alice |
| Postgres | `localhost:5432`, user/db `platform`, password `dev_password` |
| Bus | The `bus_message` table in Postgres by default; with `DEV_BUS=kafka`, Kafka at `localhost:9094` from the host, `kafka:9092` inside Docker |

`dev-up` generates `.dev/env` once (operator token, local vault key) and keeps it; deleting it loses access to the encrypted data in the local database. `scripts/dev-up.sh down` stops everything and keeps the data; `reset` also deletes the Docker volumes. Optional UIs: `docker compose --profile ui up -d` (Kafka UI :8090, pgAdmin :5050).

`bootstrap-clinic.sh` options: `--org-type individual|clinic|pharmacy|caregiver|...` (default `individual`), `--name`, `--mrn`, `--phone`, `--new`, `--no-facts`. It writes the tenant ID, API key and patient ID to `.dev/clinic.env`.

## 2. Use the record

To use a record as its owner (grants, shares, the access log, export, deletion), sign in with the local issuer and use `bin/noemr`: see the README, "Own a record", and [the command line](../cli.md). The steps below use the system key that `bootstrap-clinic.sh` created.

```bash
source .dev/current && source .dev/clinic.env
curl -s localhost:8086/v1/patients/$NOEMR_PATIENT_ID/summary -H "Authorization: Bearer $NOEMR_API_KEY"
curl -s "localhost:8086/v1/patients/$NOEMR_PATIENT_ID/facts?include_links=true" -H "Authorization: Bearer $NOEMR_API_KEY"
curl -s localhost:8086/v1/patients/$NOEMR_PATIENT_ID/documents/<source_id> -H "Authorization: Bearer $NOEMR_API_KEY"

# MCP: Claude Code, or the MCP inspector (Streamable HTTP, same URL and header)
claude mcp add --transport http noemr $NOEMR_MCP_URL --header "Authorization: Bearer $NOEMR_API_KEY"
npx @modelcontextprotocol/inspector
```

Structured facts (`POST /v1/patients/{id}/facts`) are validated and stored without a model. Uploaded documents (`POST /v1/patients/{id}/documents`) are queued on the bus and extracted by the processor, which needs a key:

```bash
export CLAUDE_API_KEY=sk-ant-...      # never commit it
scripts/run-processor.sh
```

Two providers ship. `claude` (the default) reads images, PDFs and text. `openai` speaks the Chat Completions API of OpenAI and compatible servers (Azure OpenAI, Ollama, vLLM, LM Studio):

```bash
export AI_PRIMARY_PROVIDER=openai
export OPENAI_BASE_URL=http://localhost:11434/v1   # default https://api.openai.com/v1
export OPENAI_MODEL=...                            # required
export OPENAI_API_KEY=...                          # if the server needs one
```

Whether images and PDFs are accepted depends on the server and model; a refused input fails the document rather than skipping it. `AI_FALLBACK_PROVIDER` names a second provider tried when the first fails. Audio (voice notes) is not supported by either provider. The evaluation set has been run only with Claude: run `make eval` before relying on another model.

Results arrive as `extraction.completed` on the `events` topic (any consumer; Kafka UI with `DEV_BUS=kafka`), at webhooks, and through `GET /v1/patients/{id}/documents/{source_id}`.

To receive events locally, run any HTTP server and register it. `dev-up` sets `WEBHOOK_ALLOW_PRIVATE=true`, so `http://localhost` is accepted:

```bash
curl -X POST "$NOEMR_API_URL/v1/admin/tenants/$NOEMR_TENANT_ID/webhooks" \
  -H "Authorization: Bearer $NOEMR_OPERATOR_TOKEN" -d '{"url":"http://localhost:9000/events"}'
```

Any fact write then arrives within a few seconds. Signature check and retries: [docs/api/API.md](../api/API.md#webhooks).

## 3. Tests

```bash
make check                       # fmt, vet, lint (if installed), unit tests, ontology in sync

# Integration tests: a throwaway Postgres, not the dev database
docker run -d --name noemr-test -e POSTGRES_PASSWORD=test -e POSTGRES_DB=noemr_test -p 55432:5432 postgres:16
NOEMR_TEST_DATABASE_URL='postgres://postgres:test@localhost:55432/noemr_test?sslmode=disable' \
  go test -tags=integration -count=1 ./tests/integration/
docker rm -f noemr-test

# Bus contract test: postgres runs by default in make test-integration; against the dev Kafka:
NOEMR_TEST_BUS=kafka KAFKA_BROKERS=localhost:9094 go test -tags=integration -run TestBusContract ./tests/integration/
```

The integration tests apply all migrations and seed the ontology themselves. They cover the prescription examples end to end, the fact graph, the envelope and safety rules, row-level security, encryption and backfill, document processing claims, organization types, events and the outbox, webhook delivery, rate limits, `pkg/client` against the real API, organization deletion and the channel-neutral schema.

## 4. Troubleshooting

| Symptom | Cause |
|---|---|
| `docker compose failed` | Another container or service is using 5432 or 9094 |
| `port 8086 is in use` | An API from an earlier run; `scripts/dev-up.sh down` |
| `KEY_UNAVAILABLE` / decrypt errors | `.dev/env` was regenerated, so the local vault key no longer matches the database; `scripts/dev-up.sh reset` |
| `RATE_LIMITED` | The organization used up its hour or day; raise or zero the limits with `PUT /v1/admin/tenants/{id}` |
| A webhook never arrives | `GET /v1/admin/tenants/{id}/webhooks` shows the last error (`connection_failed`, `blocked_address`, `http_…`); check the dispatcher is running |
| Processor exits at start | `CLAUDE_API_KEY` is not set (or, with `AI_PRIMARY_PROVIDER=openai`, `OPENAI_MODEL`) |
