# Export format

An export holds everything in one personal record, so it can be read without NoEMR code and restored on another host. This page is the format; `internal/export` writes and reads it.

## Getting one

`POST /v1/patients/{patient_id}/exports` (owner or custodian, signed in) builds the archive and returns its ID, size and SHA-256. `GET /v1/patients/{patient_id}/exports/{export_id}` downloads it until it expires (24 hours by default). Both are in the access log. A provider's records are not exported this way.

For systems that read FHIR, `GET /v1/patients/{patient_id}/fhir` returns current facts as a FHIR R4 Bundle ([API](../api/API.md#reading-the-record)). That is a view that cannot carry all of the record; this archive is the copy that does.

## The archive

A zip with one folder:

```text
noemr-export/
  manifest.json            format, versions, the record's kind and patient ID, and the size and SHA-256 of every other file
  patient.jsonl            the person: date of birth, sex, and name if set
  identifiers.jsonl        phone numbers, emails and other identifiers, in clear
  documents.jsonl          every source: type, sender label, received time, status; "file" names its original
  documents/<source_id>    the original files, unchanged
  holds.jsonl              documents held in the inbox, and why
  hold-releases.jsonl      who accepted each held document, and when
  removed-documents.jsonl  tombstones of removed documents: ID, times and counts only
  extractions.jsonl        each model run or structured write: model, versions, counts, and the model's output
  facts.jsonl              every version of every fact, superseded ones included, wording and details in clear
  reviews.jsonl            each person's decision about a fact: confirmed, corrected or rejected
  links.jsonl              links and retractions
  grants.jsonl             who had access, with the sign-in issuer and subject of each grantee
  grant-revocations.jsonl  when each ended grant ended, and who ended it
  access-log.jsonl         who read what, and when
  imported-history.jsonl   grants and log entries that arrived with an earlier import
  summary.html             the current facts, readable in any browser
```

- **Rows.** Each `.jsonl` file has one JSON object per line: one row of the table named in `manifest.json` `tables`, with its columns as stored. Times are RFC 3339 in UTC. Numbers are as stored. Columns that only make sense on the exporting host are left out: `tenant_id`, ciphertext (`*_enc`), blind indexes (`value_hash`, `group_key`), the derived `end_date`, and storage locations (`storage_uri`, except `inline:` for sources with no file). The meaning of fact columns is in [ENVELOPE.md](ENVELOPE.md).
- **Versions.** `format_version` changes when a reader needs new code. `schema_version` is the host's latest migration, which fixes the set of columns. `ontology_version` is the host's tag ontology.
- **Integrity.** Every file except `manifest.json` is listed with its size and SHA-256. A reader refuses an archive with a missing, extra or altered file.
- **Not exported:** this host's keys, system key hashes, claim invitations, webhook settings, events waiting for delivery, rate counters, the exports themselves, and share copies, whose keys only their links hold (each share's grant is in `grants.jsonl`). Sign-in tokens and passwords are never stored, so they are never exported.

## Restoring one

`POST /v1/imports` (signed in; multipart fields `archive` and, for a locked archive, `passphrase`) restores the archive on any NoEMR host as a new record owned by the caller:

- **New keys.** Every document, identifier, model output and fact is sealed again under the new record's keys.
- **Same IDs.** The patient, documents, facts, links and extraction runs keep their IDs, so history and links hold. If the host already holds any of them, for example the record it was exported from, the import is refused with 409 `IMPORT_COLLISION`.
- **Grants are history.** Old grants, revocations and access-log entries go into `imported_history` and give nobody access. Only the importer is granted, as owner. A person who already owns a record cannot import another (409).
- **All or nothing.** Rows are written in one transaction; if anything fails, the new record and its files are removed.
- **Checked.** An archive whose files do not match the manifest, or that is not one personal record, is refused with 422.

The round trip is tested (`tests/integration/leaving_test.go`): export, import into an empty host, export again, and the patient, identifiers, documents, extraction runs, facts and links match exactly.

## With a passphrase

`{"passphrase": "..."}` (12 characters or more) encrypts the archive. The passphrase is not stored, so NoEMR cannot decrypt the archive for someone who has lost it. The file is:

```text
"NOEMRX01" | salt (16 bytes) | iterations (uint32, big-endian) | nonce (12 bytes) | ciphertext
```

The key is PBKDF2-HMAC-SHA256 of the passphrase and salt, with the stated iterations (600,000 when written), 32 bytes long. The ciphertext is the zip under AES-256-GCM, with the 40-byte header as additional data.

## Limits

- Archives are built and read in memory, so a record's size is bounded by the host's memory. Imports accept 256 MB by default.
- A document that was still waiting for extraction when exported is restored as it was, and is not queued again.
