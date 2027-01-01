# Multi-tenancy and Encryption

How NoEMR separates organizations' data and encrypts it with per-tenant keys. Code: `pkg/vault`, `internal/tenant`, `migrations/001_organizations.sql`. Tests: `pkg/vault/*_test.go`, `tests/integration/encryption_test.go`. A client that keeps its own sensitive data can use `pkg/vault` with its own `tenant_key` table in its own database.

## 1. Two zones

| | Identity vault | Clinical store |
|---|---|---|
| What | Patient identifiers (phone, email, MRN, external); source artifacts (photos, PDFs, audio); model output and write payloads (`extraction_log`); each fact's wording (`raw_name`) and details (`data`) | The rest of `patient_fact` (type, tags, assertion, status, dates, numbers and units), `fact_link`, keyed by a random pseudonymous `patient_id` |
| How it is read | By ID only (identifier lookup, document status, re-extraction); facts' wording and details are opened after the query that selected them | SQL queries: tags, views, unit thresholds |
| Protection | **Per-tenant envelope encryption** with keys wrapped by a key-encryption key (KEK); blind indexes for lookups and grouping | Row-level security per tenant; encryption at rest by the database or its disk (a deployment choice); identifiers kept out by the extraction pipeline |

Each fact's `raw_name_enc` and `data_enc` are sealed under the record's data key with the fact ID and field in the additional data, so ciphertext cannot be moved to another fact, field or record. The current-state views group medications, conditions and allergies by `group_key`, a blind index (the record's index key) of the lowercased name; a medication's end date has its own `end_date` column. Neither the name nor the hash leaves the record's keys.

The searchable part stays in clear because it holds no direct identifiers:
- `patient_id` is a UUID.
- Identifying data fields (prescriber, patient_name, address, phone, ...) are dropped at ingest.
- Names, phone numbers, emails and long ID numbers in `raw_name` and `data` are redacted (`internal/clinical/pii.go`).
- Strict writes (API, MCP) refuse them outright.

Facts are still **pseudonymized, not de-identified**: clinical dates and rare combinations can identify a person. They remain personal data and PHI, which is why they are isolated per tenant and encrypted at rest.

## 2. Tenant separation

Isolation is enforced at four layers, so a bug in one does not expose another organization:

1. **Row-level security.** Every tenant table has a `tenant_isolation_policy`. Services run each tenant-scoped transaction as the `noemr_app` role with `app.tenant_id` set (`pkg/db.WithTenant`). A query that forgets its tenant filter still sees only that tenant's rows.
2. **Per-tenant keys.** Each tenant has its own data keys and index key, wrapped by its KEK. A database dump, a misrouted query or a backup copy holds ciphertext that only that tenant's keys open.
3. **Binding (AAD).** Every ciphertext is authenticated with `tenant_id | purpose | record ID | key version`, so ciphertext copied to another tenant's row or another record fails to decrypt. Wrapped keys are bound to their tenant as well (additional authenticated data of the wrap).
4. **Unlinkable identifiers.** Blind indexes are HMACs under a per-tenant key, so the same phone number at two clinics has unrelated index values and cannot be joined across tenants.

Storage paths are per tenant (`tenants/<tenant_id>/<source_id>`), so access rules or retention can be applied per organization.

**The limit of a shared deployment.** All tenants share one database and the services run as one identity. A compromised service process can request any tenant's keys, as long as their KEKs are usable. Organizations that cannot accept this get a **dedicated deployment** (section 8).

## 3. Key hierarchy

```
key-encryption key (KEK), used through a KeyWrapper
  platform KEK (VAULT_DEFAULT_KEK) or the tenant's own (tenants.kms_key_name)
   ├── tenant data key v1, v2, ...   AES-256-GCM     tenant_key purpose=data  (wrapped)
   └── tenant index key              HMAC-SHA256     tenant_key purpose=index (wrapped, never rotated)
          └── each value: AES-256-GCM, random 96-bit nonce, AAD = tenant|purpose|record|version
```

- **Ciphertext format:** `"NV" 0x01 | key version (4 bytes) | nonce (12) | ciphertext+tag`.
- **When keys are created:** at onboarding, or lazily on first encryption. Decrypting never creates keys.
- **Caching:** unwrapped keys stay in memory for `VAULT_KEY_CACHE_TTL` (default 5 minutes). This bounds the calls to the key wrapper, and also how long a revocation takes to bite.
- **Failure handling:** every key wrapper error fails closed (`vault.ErrKeyUnavailable`). Nothing falls back to plaintext.

## 4. What is encrypted where

| Data | Stored as |
|------|-----------|
| Patient identifiers | `patient_identifier.value_hash` (blind index for lookups) + `value_enc`; `value` NULL |
| The record's name | `patient.name_enc`, bound to `name:<patient_id>`; used only by the wrong-person check |
| Model output, write payloads, labels, notes | `extraction_log.payload_enc` |
| Webhook signing secrets | `webhook.secret_enc` |
| Events waiting for webhook delivery | `webhook_delivery.payload_enc`; dropped once delivered or given up |
| Source artifacts | Ciphertext at `tenants/<tenant>/<source>` |
| Fact wording and details | `patient_fact.raw_name_enc`, `data_enc`; `group_key` (blind index) for the views |
| Link rationale | `fact_link.rationale_enc`, bound to the link ID |
| Share copies | Ciphertext at `tenants/<tenant>/shares/<share>`, sealed first under a fresh per-share key that is returned once and not stored ([SHARES.md](../api/SHARES.md)); passcodes as PBKDF2-SHA256 hashes |
| Rest of facts and links | Not app-encrypted (queryable); RLS, identifier minimization, database encryption at rest |
| API keys, operator tokens | SHA-256 hashes (`api_key`, `ADMIN_TOKENS`, `MCP_TOKENS`) |

**Still in clear, by design or not yet done:**
- **Job and event payloads on the message bus** (the `bus_message` table, or Kafka). Delivered messages are deleted. A `DocumentJob` carries the uploader's note, which is not encrypted under the tenant's key. Events carry IDs and counts only; use broker encryption and short topic retention (section 7).
- **`event_outbox`:** events of fact writes until the dispatcher publishes them (normally under a second); IDs and counts only.
- **Tenant names and configuration**, including webhook URLs.
- **`source_document` metadata:** MIME type, size, the SHA-256 of the artifact (used for deduplication), received time.
- **Fact type, tags, assertion, status, dates, numbers and units**, as described in section 1, and a link's type, endpoints and confidence.
- **Logs:** they never contain PHI (IDs, counts and latencies only).

## 5. The key-encryption key

The repository ships one key wrapper, `local`: AES-256-GCM under a 32-byte KEK read from the environment. `scripts/dev-up.sh` generates one into `.dev/env`.

```bash
VAULT_PROVIDER=local
VAULT_DEFAULT_KEK=local://dev                  # the URI names the key; data keys are bound to it
VAULT_LOCAL_KEK=$(openssl rand -base64 32)     # keep out of source control and images
VAULT_KEY_CACHE_TTL=5m
```

Every service that handles tenant data needs these: api, processor, mcp-server, dispatcher, migrate.

- **Losing `VAULT_LOCAL_KEK` makes every tenant's encrypted data unreadable:** originals, identifiers, fact wording and details, model output. Back it up the way you back up the database, but separately from it.
- **Anyone who holds it and a copy of the database and document storage can read that data.** With the local wrapper, the KEK lives wherever the services' environment lives.

**Using a key management service or HSM instead.** Implement `vault.KeyWrapper` (`Wrap`, `Unwrap`, `Close`) for it, with its own URI scheme (for example `kms://...`), and add it to `vault.FromConfig`. The rest of the vault is unchanged:
- data keys are wrapped and unwrapped through it, with the tenant binding as additional authenticated data;
- `vault.CheckKEK` probes a key before use;
- `vault.SetTenantKEK` re-wraps one tenant's keys under another KEK (for example a key the organization controls), without re-encrypting data;
- `tenants.kms_key_name` accepts any `scheme://`.

With a KMS-backed wrapper, revoking a KEK becomes a kill switch: every operation that needs that tenant's keys fails closed within `VAULT_KEY_CACHE_TTL`, its document jobs go to `dead-letter-queue` after `BUS_MAX_DELIVERY_ATTEMPTS`, and destroying the key crypto-shreds that tenant's encrypted data. No such wrapper ships here, and the platform API has no endpoint to set a tenant's own key.

## 6. Data key rotation

`POST /v1/admin/tenants/{id}/keys/rotate` (operator token) creates a new data key version. New data uses it; old data stays readable with the version recorded in each ciphertext.

### Deletion by the owner

`POST /v1/patients/{id}/deletion` locks a personal record at once, and the dispatcher erases it when the cancellation window ends, in the same way as below: stored files, then rows (keys with them), then cached keys. Removing one document deletes its file, its facts and their links under the `noemr_eraser` role and keeps a tombstone with no content.

### Deleting an organization

`DELETE /v1/admin/tenants/{id}` removes a suspended organization's artifacts and rows, including its `tenant_key` rows. Ciphertext that survives elsewhere is then unreadable, unless a database backup still holds the wrapped keys: expire backups too. Processes that had the keys cached drop them within `VAULT_KEY_CACHE_TTL`. The searchable part of facts and links is not app-encrypted, so copies of it in backups stay readable.

## 7. Encryption in transit

| Link | Setting |
|------|---------|
| PostgreSQL | `sslmode=verify-full&sslrootcert=…` in `DATABASE_URL` |
| Kafka | `KAFKA_TLS_ENABLED=true`, `KAFKA_TLS_CA_FILE`; `KAFKA_TLS_CERT_FILE` / `KAFKA_TLS_KEY_FILE` for mutual TLS. Use broker-side encryption and short topic retention, because job notes and event summaries are not app-encrypted on topics. |
| Platform API / MCP server | `API_TLS_*` / `MCP_TLS_*`: certificate and key to serve HTTPS. With `*_TLS_CA_FILE`, clients must present a certificate signed by that CA (mutual TLS) **in addition to** their API key. Behind a load balancer, TLS usually terminates there. |
| Webhooks | HTTPS with certificate verification; private and reserved addresses refused at connection time, redirects not followed (`WEBHOOK_ALLOW_PRIVATE=false`). Event bodies carry IDs and counts only. |
| Claude API | TLS by the Anthropic client library |

## 8. Dedicated deployment

For organizations or ministries that require full isolation, run the same code as a **single-tenant deployment** on infrastructure they control: their database, object storage, message bus, KEK and region. Nothing in the code changes; the tenant count is one. This is the posture for strict data-residency regimes (DPDP, LGPD, NDPR, Kenya DPA) where the operator must not hold the data at all.

## 9. Migrating existing data

Data stored in plaintext (written without a vault) is converted by:

```bash
go run ./cmd/migrate encrypt-backfill            # all tenants; prints counts, then what is left in plaintext
go run ./cmd/migrate encrypt-backfill -tenant ID # one tenant
go run ./cmd/migrate encryption-status           # plaintext rows remaining
```

- **Resumable:** the backfill is idempotent; each step selects only rows still in plaintext.
- **Artifacts:** it re-encrypts legacy objects under the tenant prefix and deletes the plaintext object.
- **Covers:** patient identifiers, extraction payloads, facts' wording and details, and artifacts (`encryption-status` reports what is left of each).
- **Until it runs**, services read legacy plaintext through fallbacks: identifier lookups and legacy artifact keys.
- **Facts:** migration `011` adds the sealed columns and `012` drops the clear ones. `012` refuses to run while any fact is in clear, so on a database that has facts from before `011`: `migrate up` (stops at `012`), `migrate encrypt-backfill`, then `migrate up` again. `scripts/dev-up.sh` does this. Fact rows stay append-only: between `011` and `012` the only update allowed fills the empty sealed columns once.
- **Link rationale:** the same in two steps. `019` adds `rationale_enc` and `020` drops `rationale`, refusing while any link has a clear one. Between them the only update allowed moves a clear rationale into `rationale_enc` once.

Run it after configuring the vault and before declaring encryption complete.

## 10. Not done

- **Only the local key wrapper ships.** A KMS- or HSM-backed `KeyWrapper`, and an API to give a tenant its own KEK, are for deployers to add (section 5).
- **Job notes and event summaries on the bus** are not encrypted under the tenant's key.
- **No replay tool** for messages in `dead-letter-queue`.
- **mTLS identity binding:** client certificates are verified against a CA, but are not bound to a specific tenant's API key.
- **The searchable part of facts and links** (tags, dates, numbers, link types) is not app-encrypted. It relies on RLS, identifier minimization and database encryption at rest.
