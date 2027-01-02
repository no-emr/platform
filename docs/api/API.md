# Platform API, events and webhooks

Reference for the HTTP API (`cmd/api`), the events the platform publishes (`pkg/events`) and webhook delivery (`cmd/dispatcher`). The machine-readable description is [`openapi.json`](openapi.json) (OpenAPI 3.1); a test fails when it and the served routes or their scopes differ. The Go client is `pkg/client`. Agents can use the [MCP tools](../mcp/TOOLS.md) instead; both read and write the same record under the same rules.

## Authentication

| Routes | Credential |
|---|---|
| `/v1/admin/*` | Operator token, `Authorization: Bearer <token>`; its hash is in `ADMIN_TOKENS` |
| Everything else | A system key, `Authorization: Bearer nmr_…`, or a sign-in token from a configured issuer |

**System keys** belong to one organization and reach its records through their scopes: `read` (read the record), `ingest` (add documents, facts and patients; read one document's status), `write` (add and correct facts and links), `clinician` (writes are recorded as clinician-entered; healthcare providers only). The organization always comes from the key, never from the request. Keys never grant, share, claim or read the access log.

**People and apps** sign in with any OpenID Connect issuer the host lists in `NOEMR_OIDC_ISSUERS` (`https://issuer|audience`, comma separated). The token's issuer, audience, signature and expiry are checked on every request; NoEMR stores the issuer and subject, never the token. A principal reaches a record only through an active grant:

| Role | Read | Add and correct | Grant, claim, access log |
|---|---|---|---|
| `owner`, `custodian` | Yes | Yes | Yes |
| `caregiver` | Yes | Yes | No |
| `viewer` | Yes | No | No |
| `app` | Yes | If `can_write` | No |

A grant with scope `summary` opens only the visit summary, which is not built yet. A record without a grant answers 404, exactly like a record that does not exist.

**Access log.** Every read of a record, through REST or MCP and by a key or a principal, is written to `access_log` (who, under which grant, the route or tool, the fact or document opened, when) before the read runs. If the entry cannot be written, the read is refused. The entry is written in its own transaction, just before the read; a read that then fails still leaves its entry.

## Patients, documents and facts

| Endpoint | Scope | |
|---|---|---|
| `GET /v1/organization` | any key | The key's organization, `org_type`, status and scopes |
| `GET /v1/me` | signed in | The principal ID; an owner grants access to it |
| `GET /v1/patients` | `read` | For a key, the organization's patients, newest first, without identifiers (`limit`, default 50, at most 200, and `offset`). For a principal, `records`: each record it holds a grant to, with role and whether it is claimed |
| `POST /v1/patients` | `ingest` or `write` | Key: find or create a patient by identifiers (`phone` in E.164, `email`, `mrn`, `external`); 409 `PATIENT_LIMIT` for a second person in an individual record. Principal: start a personal record with `role` `owner` (one per person; 409 for a second) or `custodian` (for someone else, with optional `legal_authority`, stored as stated and not verified) |
| `GET /v1/patients/{id}/documents` | `read` | The record's documents, newest first, with `has_original` (false for structured entries). `limit` and `offset` |
| `POST /v1/patients/{id}/documents` | `ingest` or `write` | Upload an image, PDF, audio, JSON, HL7 v2 or text file. 202; the outcome arrives as `extraction.completed`. Each document gets a sender label: `owner` for a signed-in person or app with a grant, `verified` for a system key. A key forwarding a file from someone it does not know sends `sender=unknown`: the file is stored and held in the inbox (status `held`), and no model reads it until the owner accepts it |
| `POST /v1/patients/{id}/facts` | `ingest` or `write` | Store structured facts. Any invalid tag, link, missing polarity or failed safety rule refuses the whole request with 422 |
| `GET /v1/patients/{id}/documents/{source_id}` | `ingest` or `read` | Processing status, extraction counts, the facts of one document, and `summary`: plain text about what was read, for a person, once it is completed or failed. Built by code from the stored facts |
| `GET /v1/patients/{id}/documents/{source_id}/content` | `read` | The original file, decrypted and unchanged, as a download. 404 `NO_ORIGINAL` for a structured entry |
| `GET /v1/patients/{id}/facts` | `read` | Query facts |
| `GET /v1/patients/{id}/facts/{fact_id}/related` | `read` | Facts linked to a fact |
| `POST /v1/patients/{id}/facts/{fact_id}/corrections` | `ingest` or `write` | Store a new version of a fact. `reason` is required; fields left out keep the original's. 409 if the fact was already corrected |
| `POST /v1/patients/{id}/facts/{fact_id}/reviews` | signed in, with write | `{"decision": "confirmed"}` or `"rejected"`, appended with who and when. The latest decision counts: a rejected fact leaves the current views, the summaries and default queries, and stays in the history (`include_superseded`). A correction is recorded as `corrected`. 409 for a fact already corrected |
| `GET /v1/patients/{id}/facts/{fact_id}/reviews` | `read` | The decisions about a fact, oldest first. Facts returned by any query carry their latest decision as `review` |
| `POST /v1/patients/{id}/links` | `ingest` or `write` | Link two facts: `source_fact_id`, `target_fact_id`, `link_type`, optional `rationale` and `confidence`. Adding an existing link returns it |
| `POST /v1/patients/{id}/links/{link_id}/retraction` | `ingest` or `write` | Record that a link does not hold. `reason` is required |
| `GET /v1/tags` | any | Search the tag ontology: `axis`, `search`, `parent_tag`, `limit`, `offset` |
| `GET /v1/patients/{id}/timeline` | `read` | Facts in chronological order |
| `GET /v1/patients/{id}/summary` | `read` | Current conditions, medications, allergies and recent labs |

**FHIR bundles.** A JSON upload (`application/fhir+json`, `application/json` or `document_type=fhir_bundle`) is read as a FHIR R4 Bundle by code, not by the model: `Condition`, `AllergyIntolerance`, `MedicationRequest`, `MedicationStatement` (with a referenced `Medication`), `Observation` (one fact per component), `Immunization`, `Procedure`, `Encounter` (a visit; planned and cancelled ones are not read), `CarePlan` (one instruction with its activities as written; draft and revoked plans are not read), `DiagnosticReport` (an imaging report with its conclusion as written; a lab report is read through its results when they are all in the bundle and it has no conclusion of its own, and is otherwise not read) and `FamilyMemberHistory` (one fact per condition, about the family, with the relative as written). Each fact keeps the source's text, status, verification status as polarity, dates (a year or month alone is not taken as a day), doses and values as written, and the codes the source gave. Entries marked `entered-in-error` are skipped. Other resources are counted in the document summary and not read. The bundle's `timestamp` is the date for facts with none of their own. The configured model is then asked only for tags, from the facts' wording; if that call fails, nothing is stored and the document is `failed`. JSON that is not a Bundle fails.

**HL7 v2 messages.** A message in the pipe-delimited encoding (`x-application/hl7-v2+er7`, `application/hl7-v2`, `document_type=hl7v2`, or plain text starting with `MSH`) is read by code, not by the model: `OBX` results (one fact each, with the value, units, reference range, abnormal flag as interpretation, and the observation or order date; results marked wrong or deleted are skipped, "could not be obtained" is not read), `AL1` allergies (severity, reactions, date), `DG1` diagnoses (admitting and working diagnoses as possible) and `RXA` vaccines given (refused or not given as absent; deleted ones skipped). Codes are kept by coding system (`LN`, `SCT`, `I10`, `RXNORM`, `CVX`, `NDC`). `PID-5` is used for the wrong-person check only. Other segments are counted in the summary and not read. Tags come from the model as for FHIR bundles. The platform does not listen on MLLP: an interface engine or a small listener posts each message to this route.

**Voice notes.** Audio is transcribed by the server in `TRANSCRIBE_BASE_URL`, any OpenAI-compatible `/audio/transcriptions` API (OpenAI, Groq, Azure OpenAI, or a local Whisper server), then read by the model with the voice note prompt. The transcript is held in memory for that call only and is not stored. Without a transcription server, a voice note fails with the reason recorded and no model call.

## Grants and claiming (signed-in owner or custodian)

| Endpoint | |
|---|---|
| `GET /v1/patients/{id}/grants` | Every grant, ended ones included |
| `POST /v1/patients/{id}/grants` | `principal_id`, `role` (`caregiver`, `viewer` or `app`), optional `scope` (`record`, `summary`), `can_write` (apps only), `starts_at`, `expires_at` (required for apps) |
| `POST /v1/patients/{id}/grants/{grant_id}/revocation` | End a grant from the next request on. The owner's and custodian's grants cannot be ended here. 409 if already ended |
| `POST /v1/patients/{id}/claim/invitations` | Custodian: a one-time `token` for the owner, valid 7 days, shown once and stored only as a hash |
| `POST /v1/patients/{id}/claim` | The owner, signed in, sends `{"token": ...}`. A wrong, used or expired token is a 404 |
| `POST /v1/patients/{id}/claim/confirmation` | Custodian: the owner's grant starts and every custodian grant ends |
| `GET /v1/patients/{id}/access-log` | Who opened the record, newest first. `limit`, `offset` |

Only the owner or custodian grants. A caregiver, viewer or app cannot pass access on, so the grant list shows everyone who can get in. Ending a grant stops future reads; it cannot recall what was already read.

## Leaving (signed-in owner or custodian)

| Endpoint | |
|---|---|
| `POST /v1/patients/{id}/exports` | Write the whole record to one archive. Optional `{"passphrase": ...}` (12 characters or more) encrypts it; the passphrase is not stored. Returns `export_id`, `expires_at`, `size_bytes`, `sha256`. 409 `NOT_PERSONAL_RECORD` for a provider's record |
| `GET /v1/patients/{id}/exports/{export_id}` | Download it until it expires (24 hours): `application/zip`, or `application/octet-stream` with a passphrase. 404 once expired |
| `POST /v1/patients/{id}/deletion` | `{"confirm_patient_id": ...}` repeating the record's ID. The token must come from a sign-in within the last 10 minutes (`auth_time`, else `iat`), or 401 `SIGN_IN_AGAIN`. The record locks at once: every grant and key stops. 202 with `erase_after`; the dispatcher then erases documents, facts, links, grants, logs, identifiers and keys. Personal records only |
| `DELETE /v1/patients/{id}/deletion` | Cancel during the window (`NOEMR_DELETION_WINDOW`, default 72 hours); the record and its grants open again. The only call a locked record accepts |
| `DELETE /v1/patients/{id}/documents/{source_id}` | Remove one document: its file, the facts that came from it and every later version of them, their links and its extraction runs. A tombstone keeps the ID, received and removed times, and the count. Repeating returns the tombstone |
| `POST /v1/imports` | Any signed-in person: multipart `archive` (and `passphrase` if locked) restores an export as a new record they own, under new keys and with the same IDs. Old grants arrive as history only. 409 `IMPORT_COLLISION` if this host holds the archive's IDs, or if the caller already owns a record; 422 `INVALID_ARCHIVE` |

The archive is described in [EXPORT.md](../data-model/EXPORT.md). Export calls are in the access log. Removal runs as a separate database role (`noemr_eraser`), so the application role still cannot delete facts or links. Webhooks are not told about removals yet.

Not built yet: inviting a person to a grant by email (they share their principal ID from `GET /v1/me` instead), and the handover of a child's record at adult age.

### Inbox (signed-in owner or custodian)

| Route | |
|---|---|
| `PUT /v1/patients/{id}/name` | `{"name": ...}`: the record's name, stored encrypted, used only by the wrong-person check |
| `GET /v1/patients/{id}/inbox` | Held documents: `reason` (`unknown_sender` or `wrong_person`), `sender`, type, size and times. No content; open the original to decide |
| `POST /v1/patients/{id}/inbox/{source_id}/acceptance` | Queue a held document for extraction. After a `wrong_person` hold, this confirms the document is this person's. 409 `NOT_HELD`. To decline, remove the document (`DELETE /v1/patients/{id}/documents/{source_id}`) |

**Wrong-person check.** The extraction returns the patient name printed on a document. When the record has a name and the two share no word (ignoring case, accents, punctuation, order and titles), nothing is stored: the document is held and `extraction.completed` reports `status` `held`, so the sending app can ask who it is for. NoEMR never moves a document to another record. Only the outcome is logged, never either name; the name on the document stays only in the encrypted model output. A missing name on either side passes. The caption sent with a held document is not kept.

### Sharing

| Route | |
|---|---|
| `GET /v1/patients/{id}/shares` | The record's shares: `state` (active, expired, ended, disabled), `failed_passcodes`, `left_out`, `documents` |
| `POST /v1/patients/{id}/shares` | Owner or custodian. `{"expires_at", "passcode", "leave_out"}` freezes the visit summary and its cited originals into an encrypted copy. Returns the `key` once |
| `POST /v1/patients/{id}/shares/{share_id}/revocation` | End the share and delete its copy |
| `POST /v1/shares/{share_id}/open` | No key or sign-in. `{"passcode", "viewer_name"}` returns the encrypted copy. 401 `WRONG_PASSCODE`, 410 `SHARE_DISABLED` after 5, 404 if missing, expired or ended |

How the link and the copy work is in [SHARES.md](SHARES.md). Making a share and each opening are in the access log; an opening has `actor` `share:<id>` and the `viewer_name` typed, which is not verified.

Uploads and fact writes accept an `Idempotency-Key` header: repeating a key returns the first result and stores nothing new. Write bodies are strict: an unknown field is a 400.

### Reading the record

The four read endpoints answer exactly as the MCP tools `get_facts`, `get_related_facts`, `get_timeline` and `get_patient_summary`. Parameters and responses are described in [TOOLS.md](../mcp/TOOLS.md).

`GET /v1/patients/{id}/visit-summary` is the one-page visit summary, built by code from current facts: allergies, medications, conditions and results from the last year. It is the only read a `summary`-scope grant allows (keys need `read`). Each section has a state:

| State | Meaning |
|---|---|
| `recorded` | At least one current fact, each with its `source_id` |
| `none_known` | No current fact, and a source stated there are none (an absent fact, such as "NKDA") |
| `not_recorded` | Nobody has said. This is not evidence of absence |
| `needs_review` | A fact in the section failed a safety check and is unconfirmed |

When other sources recorded the same item differently, they are listed beside it in `also_recorded`. Nothing is judged or merged.

`GET /v1/patients/{id}/fhir` returns current facts as a FHIR R4 `collection` Bundle (`application/fhir+json`), for systems that read FHIR. It is a view, not the archive, and it is in the access log. CI checks a sample record's view with the HL7 FHIR validator against base R4 (`make fhir-validate`); it is not checked against the International Patient Summary or any other profile.

| Fact type | Resource |
|---|---|
| `FACT_CONDITION` | `Condition` |
| `FACT_ALLERGY` | `AllergyIntolerance`: `code.text` is the allergen, the reaction as written |
| `FACT_MEDICATION` | `MedicationStatement`: the dose as written, in `dosage.text` and, with value and unit, `doseQuantity` |
| `FACT_LAB`, `FACT_VITAL` | `Observation` with the value and unit as written; `status` is `unknown` |
| `FACT_IMMUNIZATION` | `Immunization` |
| `FACT_PROCEDURE` | `Procedure`; `status` is `unknown` |
| `FACT_ENCOUNTER` | `Encounter`: the wording in `type`, the visit class as a v3 code when the wording names one (otherwise `UNK`), `reasonCode`, `period`; `status` as stated, otherwise `unknown` |
| `FACT_INSTRUCTION` | `CarePlan`: the wording as `title`, activities as written; `status` as stated, otherwise `unknown`; `intent` as stated, otherwise `plan` |
| `FACT_IMAGING_REPORT` | `DiagnosticReport` in the `RAD` category, with the conclusion as written |
| Any fact about a relative (`subject` is `family`) | `FamilyMemberHistory`: the relative as written, one condition with its onset and outcome as written; `status` is `partial` |

- The source's wording is `code.text` (or `medicationCodeableConcept.text`, `vaccineCode.text`). Codings are only the codes the source gave (`external_codes`); codes from tag mappings are never added, since none is verified.
- Polarity: `absent` is `refuted`, `possible` is `provisional`, `unknown` is `unconfirmed`. `present` sets no verification status, since it means a source said so, not that anyone confirmed it. An absent medication is `not-taken`, an absent immunization or procedure `not-done`.
- Dates are the fact's stated or document date. A fact with only a received time has none; an immunization then says `date not recorded`. An allergy a source states without saying it resolved is `active`: FHIR requires a clinical status and has no `unknown`.
- A fact that failed a safety check and is not confirmed carries a `note` naming the reasons.
- Left out, and counted in the `NoEMR-Facts-Not-Carried` header: other fact types (symptoms, devices, social history and the rest), negatives that FHIR needs a coded concept for ("no known allergies", "no family history of cancer", an instruction not to do something), and immunizations of uncertain polarity.

- Parameters go in the query string under the same names. Lists are comma-separated or repeated: `fact_types=FACT_LAB,FACT_VITAL`.
- An unknown or malformed parameter is a 400. A mistyped filter never silently returns the wrong part of a record.
- Superseded facts and facts with assertion `absent` ("no chest pain") are left out unless asked for.

```bash
curl "$NOEMR_API_URL/v1/patients/$PATIENT/summary" -H "Authorization: Bearer $KEY"
curl "$NOEMR_API_URL/v1/patients/$PATIENT/facts?fact_types=FACT_LAB&tags_any=ORGAN_RENAL&start_date=2026-01-01&include_links=true" -H "Authorization: Bearer $KEY"
curl "$NOEMR_API_URL/v1/patients/$PATIENT/timeline?group_by=month" -H "Authorization: Bearer $KEY"
```

`allergy_status: not_recorded` in a summary means nobody has asked. It is not evidence of no allergies. Do not rely on facts marked `needs_review` before a clinician has checked them.

## Organizations (operator)

| Endpoint | |
|---|---|
| `POST /v1/admin/tenants` | Create an organization, its first API key (shown once) and optionally its first patient |
| `GET /v1/admin/tenants`, `GET /v1/admin/tenants/{id}` | Read |
| `PUT /v1/admin/tenants/{id}` | Replace name, status and settings. `org_type` cannot change; an omitted rate limit keeps its value |
| `DELETE /v1/admin/tenants/{id}` | Delete permanently (below) |
| `POST`, `GET /v1/admin/tenants/{id}/api-keys`, `DELETE …/api-keys/{key_id}` | Issue (shown once), list, revoke |
| `POST /v1/admin/tenants/{id}/keys/rotate` | New encryption key version |
| `POST`, `GET /v1/admin/tenants/{id}/webhooks`, `DELETE …/webhooks/{webhook_id}` | Register, list, remove webhooks |

### Deleting an organization

Deletion is permanent and takes two steps, so one mistaken call cannot destroy a record:

1. `PUT` the organization with `"status": "suspended"`. Its API keys stop working at once.
2. `DELETE` it. An active organization is refused with 409 `TENANT_ACTIVE`.

This removes the stored documents and every row of the organization: patients, facts, links, logs, API keys, webhooks and its encryption keys. If it fails midway, repeat the call. It does **not** reach database or storage backups, or messages still retained on the bus; expire those yourself. Other services may hold the organization's encryption keys in memory for up to `VAULT_KEY_CACHE_TTL`. Check your legal retention duties first: the source documents are the legal record.

## Rate limits

Each organization has `rate_limit_per_hour` and `rate_limit_per_day` (default 3,600 and 50,000; 0 is unlimited). Every API request with one of its keys and every MCP tool call counts, across all services and replicas. Hours and days are fixed UTC periods. Operator routes are not limited.

Over the limit, the API answers 429 `RATE_LIMITED` with a `Retry-After` header in seconds, and MCP tools return the error code `RATE_LIMITED`. Refused requests are not counted.

## Events

| Type | When | Besides the envelope |
|---|---|---|
| `extraction.completed` | A document was processed, or failed | `patient_id`, `source_id`, `client_ref`, `document_type`, `status` (`completed`, `partial`, `failed`, `held`), counts, `fact_ids`, `facts_needs_review`, `replayed`. For the plain-text summary, read `GET /v1/documents/{id}` |
| `facts.recorded` | Structured facts were written through the API or MCP | `source_id`, `fact_ids`, `links_stored` |
| `fact.corrected` | A fact got a new version | `source_id`, `fact_id`, `superseded_fact_id` |
| `fact.reviewed` | A person confirmed or rejected a fact | `fact_id`, `review_id`, `decision` |
| `link.added`, `link.retracted` | A link between existing facts changed | `link_id`, `link_type`, `source_fact_id`, `target_fact_id` |
| `document.removed` | The owner removed a document, its file and the facts from it | `source_id`, `facts_removed` |
| `inbox.accepted` | The owner accepted a held document; its `extraction.completed` follows | `source_id` |
| `grant.created`, `grant.revoked` | Access to the record was given or ended | `grant_id`, `principal_id`, `role`, `scope`, `expires_at` |
| `share.created`, `share.opened`, `share.revoked` | A share link was made, opened with the right passcode, or ended | `share_id`, `grant_id`, `expires_at`; `reason` when ended (`ended`, `document_removed`) |
| `deletion.requested`, `deletion.cancelled` | The record was locked for erasure, or unlocked in time | `erase_after` when requested |
| `record.erased` | The record was erased | nothing: the envelope's `tenant_id` names it |

Every event has `type`, `event_id`, `tenant_id` and `occurred_at`. Changes to facts and links also have `patient_id`, `origin` (`api`, `agent`, `clinician`) and `recorded_by` (the key that wrote, so a client can skip its own changes). Removals, grants, shares and deletion have `patient_id` and `by`: the acting person (`principal:<id>`), key (`key:<id>`) or share link (`share:<id>`). Facts extracted from a document are reported only by `extraction.completed`. Grants behind share links are reported only as share events. Share events never carry the key, the passcode or the name a viewer typed.

`record.erased` reaches the events topic only: the record's webhooks are erased with it. It is published once, after erasure, and is not retried if the bus refuses it.

```json
{"type": "fact.corrected", "event_id": "…", "tenant_id": "…", "occurred_at": "2026-12-01T09:30:00Z",
 "patient_id": "…", "origin": "agent", "recorded_by": "key:…",
 "source_id": "…", "fact_id": "…", "superseded_fact_id": "…"}
```

Events carry IDs and counts only, never clinical content.

**Guarantees.** Delivery is at least once. A fact write and its event are committed together, so there is no write without its event. Consumers must:
- deduplicate by `event_id` (for `extraction.completed`, by `source_id`: a redelivered job publishes a new event with `replayed: true`);
- ignore event types they do not know; new ones can be added;
- not rely on order. Webhook retries reorder events, so read the record for the current state.

Receive events through webhooks, or consume the `events` topic directly under your own consumer name (`pkg/bus`: a subscription on the PostgreSQL bus, a consumer group on Kafka).

## Webhooks

The operator registers an endpoint for an organization (at most 10 each):

```bash
curl -X POST "$NOEMR_API_URL/v1/admin/tenants/$TENANT/webhooks" -H "Authorization: Bearer $NOEMR_OPERATOR_TOKEN" -d '{
  "url": "https://feed.example.org/noemr", "label": "lab feed", "event_types": ["extraction.completed"]}'
# -> {"webhook": {...}, "secret": "whsec_..."}   the secret is shown once
```

Without `event_types`, every event is sent. The URL must be `https` and must not resolve to a private or reserved address; redirects are not followed. `WEBHOOK_ALLOW_PRIVATE=true` lifts the first two for local development.

Each delivery is a `POST` with the event JSON as its body and these headers:

| Header | |
|---|---|
| `NoEMR-Event-Id`, `NoEMR-Event-Type` | As in the body |
| `NoEMR-Signature` | `t=<unix seconds>,v1=<hex HMAC-SHA256 of "<t>.<raw body>" under the secret>` |

**Always verify the signature**, over the raw body, before parsing it, and reject timestamps more than 5 minutes off. In Go:

```go
body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
if err != nil || events.VerifySignature(secret, r.Header.Get(events.HeaderSignature), body, time.Now(), 0) != nil {
    http.Error(w, "invalid signature", http.StatusUnauthorized)
    return
}
event, err := events.Decode(body) // then switch on event.Type
```

Answer with any 2xx within 10 seconds and do slow work afterwards. Anything else is retried, with waits doubling from 10 seconds to 6 hours; after 15 attempts (about a day) the delivery is given up. `GET …/webhooks` shows pending and failed counts and the last error. A given-up delivery cannot be resent; read the record to catch up. Deliveries of a suspended organization wait until it is active again. The settings are the `WEBHOOK_*` variables in [.env.example](../../.env.example).

## Go client

```go
c := client.New("https://noemr.example.org", nil)

p, err := c.ResolvePatient(ctx, key, client.Identifier{Kind: "mrn", Value: "MRN-1"})
rec, err := c.RecordFacts(ctx, key, p.PatientID, client.FactWrite{
    IdempotencyKey: "lab-42",
    Facts: []client.NewFact{{FactType: "FACT_LAB", RawName: "eGFR 41", Tags: []string{"FACT_LAB", "LAB_RENAL_FUNCTION"}, Confidence: 1,
        Data: map[string]interface{}{"test_name": "eGFR", "value": 41, "unit": "mL/min/1.73m2"}}},
})
sum, err := c.PatientSummary(ctx, key, p.PatientID)
page, err := c.GetFacts(ctx, key, p.PatientID, client.FactQuery{FactTypes: []string{"FACT_LAB"}})
```

Also `UploadDocument`, `GetDocument`, `RelatedFacts`, `Timeline` and `Organization`. Errors are `*client.APIError` with the code and details below; `client.IsRateLimited(err)` gives the time to wait.

## Errors

`{"error": {"code": "…", "message": "…", "details": {…}}}`

| Status | Codes |
|---|---|
| 400 | `INVALID_REQUEST`, `INVALID_DOCUMENT`, `INVALID_TAG`, `INVALID_ARGUMENT`, `INVALID_DATE_RANGE`, `INVALID_TENANT`, `INVALID_WEBHOOK` |
| 401, 403 | `UNAUTHENTICATED`; `FORBIDDEN` (the key lacks the scope) |
| 404 | `NOT_FOUND`, `PATIENT_NOT_FOUND`, `FACT_NOT_FOUND` |
| 409 | `IDENTIFIER_CONFLICT`, `PATIENT_LIMIT`, `IDEMPOTENCY_CONFLICT`, `TENANT_ACTIVE` |
| 422 | `INVALID_FACTS`; `details` has `problems` and, when they apply, `unknown_tags` with `suggestions`, `unknown_link_types`, `safety_rules` |
| 429 | `RATE_LIMITED` |
| 500, 501, 503 | `INTERNAL`; `ENCRYPTION_NOT_CONFIGURED`; `KEY_UNAVAILABLE` |
