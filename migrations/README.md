# Database migrations

Forward-only SQL files applied in numeric order by `cmd/migrate`. Never edit a migration that has been applied anywhere; add a new file.

Applied migrations are tracked by version and name in `schema_migrations`. `migrate up` refuses a database whose recorded names differ from these files. A client that keeps its own database has its own sequence there.

| File | Creates |
|------|---------|
| `001_organizations.sql` | `noemr_app` role, `tenants` (immutable `org_type`, optional `kms_key_name`), `api_key` (hashed, scoped), `tenant_key` (wrapped per-tenant keys) |
| `002_patients.sql` | `patient` (one per `individual` organization, SQLSTATE `NE001`), `patient_identifier` (blind index + ciphertext, E.164 phones) |
| `003_source_documents.sql` | `source_document`: raw inputs, processing status and the processor's leased claim |
| `004_ontology.sql` | `canonical_tag`, `canonical_tag_relation`, `canonical_tag_code` (ATC, ICD-11, LOINC), `ontology_version` |
| `005_patient_facts.sql` | append-only `patient_fact` with the envelope and its CHECKs; `v_effective_facts`, `v_current_medications`, `v_active_conditions`, `v_allergies` |
| `006_fact_links.sql` | append-only `fact_link`, `effective_fact_id()`, `v_effective_links` |
| `007_extraction_log.sql` | `extraction_log`: model and versions, counts, encrypted payload |
| `008_events_webhooks_limits.sql` | `event_outbox`, `webhook` and `webhook_delivery` (encrypted secret and payload), `tenant_usage` (request counts); higher default rate limits |
| `009_individual_default.sql` | `tenants.org_type` defaults to `individual` |
| `010_access.sql` | `principal` (issuer and subject; no RLS, like `api_key`), append-only `access_grant`, `grant_revocation` and `access_log`, `claim_invitation` (token hash); policies on `app.principal_id` and `app.claim_token_hash`; link origin `person` |
| `011_fact_encryption.sql` | `patient_fact.raw_name_enc`, `data_enc` (sealed, bound to the fact ID), `group_key` (blind index the current-state views group by), `end_date`; the views use them, falling back to clear text until `012` |
| `012_drop_clear_facts.sql` | Drops `patient_fact.raw_name`, `data` and their index; the views group on `group_key` alone; facts are strictly append-only again. Refuses to run until `migrate encrypt-backfill` has sealed every fact |
| `013_record_export.sql` | `record_export`: archives of a personal record, kept under the record's keys until they expire |
| `014_imported_history.sql` | `imported_history`: grants, revocations and access-log entries that came with an imported record; history only, append-only |
| `015_erasure.sql` | Tenant status `deleting` (a locked record); `record_deletion`; `document_tombstone`; the `noemr_eraser` role, the only role besides the owner that may delete facts and links, used only by `internal/erase`; a trigger refusing deletes of facts and links by `noemr_app` |
| `016_shares.sql` | `share`, `share_source`, `share_failure` (wrong passcodes, append-only); a policy showing one share by `app.share_id` before its record is known; `access_log.viewer_name` |
| `017_intake.sql` | `source_document.sender` and status `held`; `document_hold` and `hold_release` (append-only); `patient.name_enc`; `fact_review` (append-only); `v_effective_facts` leaves out facts whose latest review is `rejected` |
| `018_bus.sql` | The PostgreSQL message bus: `bus_subscription` (seeded with the platform's routes) and `bus_message`; not tenant tables, and `noemr_app` has no access |
| `019_link_rationale_encryption.sql` | `fact_link.rationale_enc` (sealed, bound to the link ID); `v_effective_links` carries it; one update allowed to move a clear rationale into it |
| `020_drop_clear_link_rationale.sql` | Drops `fact_link.rationale`; links are strictly append-only again. Refuses to run until `migrate encrypt-backfill` has sealed every rationale |
| `021_ownership_events.sql` | `noemr_eraser` may insert into `event_outbox`, so document removal publishes `document.removed` and `share.revoked` in its own transaction |
| `022_hl7v2_documents.sql` | `hl7v2` is a document type: HL7 v2 messages are read by code, like FHIR bundles |

## Running

```bash
export DATABASE_URL=postgresql://platform:dev_password@localhost:5432/platform?sslmode=disable
go run ./cmd/migrate up             # apply pending migrations, then seed ontology/tags.json
go run ./cmd/migrate status
go run ./cmd/migrate seed-ontology  # after regenerating ontology/tags.json
```

Each migration runs in one transaction.

## Row-level security

Every tenant table has `tenant_isolation_policy` on `current_setting('app.tenant_id')`. The schema owner bypasses RLS, so services run each tenant-scoped transaction through `pkg/db.WithTenant`:

```sql
SET LOCAL ROLE noemr_app;                         -- NOBYPASSRLS role created by 001
SELECT set_config('app.tenant_id', $1, true);     -- transaction-local
```

The derived views filter on `app.tenant_id` explicitly because views run with their owner's rights on PostgreSQL 14. The connecting user must be a member of `noemr_app` (001 grants it to the user running migrations; grant it to service users if they differ). `DB_APP_ROLE` overrides the role name; empty disables `SET ROLE`.

`noemr_app` has `SELECT, INSERT` only on `patient_fact`, `fact_link` and `extraction_log`; corrections are new facts with `supersedes_fact_id`, and links are removed by inserting a retraction row (`retracts_link_id`).

The envelope rules are in [docs/data-model/ENVELOPE.md](../docs/data-model/ENVELOPE.md).
