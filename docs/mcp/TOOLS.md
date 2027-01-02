# MCP tools

Reference for the NoEMR MCP server (`cmd/mcp-server`, `internal/mcp`). The server publishes each tool's JSON schema, generated from the Go input structs; when this document and the schema disagree, the schema is right.

## Connecting

| Transport | Authentication |
|---|---|
| Streamable HTTP, `:8085/mcp` | `Authorization: Bearer <token>`: a person's or app's sign-in token from an issuer in `NOEMR_OIDC_ISSUERS`, a tenant API key, or a static token from `MCP_TOKENS` |
| stdio, `go run ./cmd/mcp-server --stdio` | None; the process runs as `MCP_TENANT_ID` with `MCP_STDIO_SCOPES` |

Read tools need the `read` scope; write tools `ingest` or `write`; `list_tags` any credential. A signed-in person or app has no scopes: their grant on the record decides, as over REST (a viewer reads, a caregiver or an app granted write also writes). Every tool that names a patient is authorized by `internal/access`, the same check as the HTTP API, and every read is written to the access log first; a read that cannot be logged is refused. The tenant comes from the credential or the grant and is never an argument. No tool grants, shares, exports, deletes, claims, reviews or accepts inbox items.

**Stateless.** The HTTP transport keeps no session on the server: every request is authenticated by its own bearer token, so any instance behind a load balancer or Cloud Run answers any request, and a restart loses nothing. No tool sends requests back to the client.

**Discovery.** With `NOEMR_OIDC_ISSUERS` and `NOEMR_MCP_PUBLIC_URL` set (the endpoint as clients reach it, such as `https://noemr.example/mcp`), the server publishes protected resource metadata (RFC 9728) at `/.well-known/oauth-protected-resource/mcp`, naming the issuers, and a 401 points to it in `WWW-Authenticate`. An MCP client signs the person in with one of those issuers and sends the token. The token's audience must be the one configured for that issuer. Every tool call counts against the organization's [rate limits](../api/API.md#rate-limits). Dates are `YYYY-MM-DD`.

## What a fact looks like

Every returned fact carries its [envelope](../data-model/ENVELOPE.md):

- `fact_id`, `fact_type`, `raw_name`, `tags`, `confidence`, `source_id`, and `data` (type-specific)
- `ts` and `ts_source` (`stated`, `document`, or `received` when the source had no date)
- `assertion`: `present`, `absent`, `possible`, `unknown`
- `subject`, only when it is `family`; `status`, for medications, conditions and allergies
- `quantity`, for labs and vitals: `value` and `unit` as written, plus `value_normalized`, `unit_normalized` and `analyte` when recognized
- `needs_review` and `review_reasons`, when a safety-critical rule failed
- `review`, a person's latest decision about the fact: `confirmed`, `corrected` or `rejected`. Rejected facts are left out unless `include_superseded` is set. No tool reviews facts or accepts inbox items

Superseded facts and facts with assertion `absent` are left out of queries unless asked for.

## Read tools

`get_facts`, `get_related_facts`, `get_timeline` and `get_patient_summary` are also [REST endpoints](../api/API.md#reading-the-record).

### list_tags

Searches the [tag ontology](../design.md#6-ontology-and-graph). Use it to find valid tags for the other tools.

| Argument | |
|---|---|
| `axis` | `FACT`, `ORGAN`, `MEDCLASS`, `COND`, `SYMPTOM`, `PROC`, `EVENT`, `LAB`, `VITAL`, `ASSERT`, `TEMP`, `SEV`, `SOCIAL`, `DEMO`, `ALLERGEN` |
| `search` | Text in tag IDs, names, definitions, synonyms and examples |
| `parent_tag` | Return all descendants of this tag |
| `limit`, `offset` | Limit 1-200, default 50 |

Returns `tags`, `total_count`, `has_more`, `ontology_version`. A tag's `codes` are its ATC, ICD-11 and LOINC mappings, each with `match` and `verified`.

### get_facts

| Argument | |
|---|---|
| `patient_id` | Required |
| `fact_types` | `FACT_*` types |
| `tags_any`, `tags_all`, `tags_exclude` | Each tag includes its descendants |
| `start_date`, `end_date`, `min_confidence` | |
| `assertions` | Only these polarities; overrides `include_negated` |
| `include_negated` | Include `absent` facts; default false |
| `include_historical` | Include `TEMP_PAST` / `ASSERT_HISTORY_OF` facts; default true |
| `include_superseded` | Include facts replaced by corrections |
| `needs_review` | Only flagged facts |
| `include_links` | Also return the links touching these facts |
| `order_by` | `ts DESC` (default), `ts ASC`, `confidence DESC`, `fact_type ASC` |
| `limit`, `offset` | Limit 1-500, default 100 |

Returns `facts`, `links` (when asked for), `total_count`, `has_more`.

```json
{"patient_id": "…", "fact_types": ["FACT_LAB"], "tags_any": ["ORGAN_RENAL"], "start_date": "2026-01-01"}
```

### get_related_facts

Walks the fact graph breadth-first from one fact. Links follow corrections to the latest version of each fact.

| Argument | |
|---|---|
| `patient_id`, `fact_id` | Required |
| `link_types` | Canonical names from "Fact Link Types" in `ontology/canonical-tags.md` |
| `direction` | `both` (default), `outgoing`, `incoming` |
| `depth` | 1-3 hops, default 1 |

Returns `root_fact_id`, `facts` (at most 200), `links`, `truncated`. A link has `link_id`, `source_fact_id`, `link_type`, `inverse`, `target_fact_id`, `rationale`, `confidence`, `origin`.

### get_timeline

Arguments: `patient_id` (required), `organ_systems` (`ORGAN_*` tags, descendants included), `fact_types`, `start_date`, `end_date`, and `group_by` (`day`, `week`, `month`, `year`, `none`; `none` groups by day).

Returns `timeline` (periods in ascending order, each with `events`), `date_range`, `total_count`, and `truncated` when there are more than 500 events.

### get_patient_summary

| Argument | |
|---|---|
| `patient_id` | Required |
| `sections` | Default: `conditions`, `possible_conditions`, `medications`, `allergies`, `recent_labs`. Also: `recent_vitals`, `procedures`, `family_history`, `social_history`, `immunizations` |
| `lab_lookback_days` | For labs and vitals, default 90 |

Returns `patient_id`, `summary_generated_at`, `sections`, `needs_review` (flagged facts), and `allergy_status`:

- `recorded`: at least one current allergy
- `none_known`: no current allergy, and a negative statement is on file
- `not_recorded`: nothing on file. This is not evidence of no allergies.

## Write tools

Validation is strict: if anything is invalid, nothing is stored. Each write records the credential and an origin: `agent`, or `clinician` when the credential has the `clinician` scope. Each also emits an [event](../api/API.md#events).

| Tool | Required | Optional | Returns |
|---|---|---|---|
| `record_fact` | `patient_id`, `fact_type`, `raw_name`, `assertion`, `tags`, `confidence` | `subject`, `status`, `data`, `date`, `links`, `note`, `idempotency_key` | `fact_id`, `source_id`, `links_stored`, `replayed` |
| `correct_fact` | `patient_id`, `fact_id`, `reason` | `raw_name`, `assertion`, `subject`, `status`, `data`, `tags`, `confidence` | `fact_id`, `superseded_fact_id`, `source_id` |
| `link_facts` | `patient_id`, `source_fact_id`, `target_fact_id`, `link_type` | `rationale`, `confidence` | `link_id` |
| `retract_link` | `patient_id`, `link_id`, `reason` | | `retracted_link_id` |

- **`record_fact`**: "no known drug allergies" is a `FACT_ALLERGY` with assertion `absent`. Each link is `{target_fact_id, relationship, rationale, confidence}`. Repeating an `idempotency_key` returns the first result with `replayed: true`; the field is omitted otherwise.
- **`correct_fact`**: stores a new version. Omitted fields keep the original's values; `data` and `tags` replace the whole original when given. When changing `assertion` to or from `absent`, also send `tags` whose `ASSERT_*` tag agrees, or the write is refused as contradictory. Only the latest version can be corrected.
- **`link_facts`**: inverse link names are accepted and flipped. Repeating an existing link returns it.

```json
{"patient_id": "…", "fact_type": "FACT_ALLERGY", "raw_name": "Penicillin - rash", "assertion": "present", "status": "active",
 "data": {"allergen": "Penicillin", "reaction": "rash"}, "tags": ["FACT_ALLERGY", "MEDCLASS_PENICILLIN"], "confidence": 1}
```

## Errors

A failed call has `isError` set and returns `{"error": {"code", "message", "details"}}`.

| Code | Meaning |
|---|---|
| `UNAUTHENTICATED`, `FORBIDDEN` | No tenant for this session; the credential may not do this with the record |
| `PATIENT_NOT_FOUND`, `FACT_NOT_FOUND`, `LINK_NOT_FOUND` | Not found for this tenant or patient |
| `INVALID_TAG` | Unknown tag; `details` has suggestions |
| `INVALID_ARGUMENT`, `INVALID_DATE_RANGE` | |
| `INVALID_FACT` | Missing or contradictory assertion, invalid status, or a failed safety rule |
| `INVALID_LINK` | Unknown link type, or one that does not connect these fact types |
| `CONFLICT` | Fact already corrected, link already retracted, or an idempotency key reused for another patient |
| `RATE_LIMITED` | The organization's hourly or daily limit is used up; `details` has `period` and `retry_after_seconds` |
| `DATABASE_ERROR` | |
