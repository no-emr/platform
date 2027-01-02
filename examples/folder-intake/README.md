# Folder intake

A minimal channel app. It watches a folder and uploads each new file (a
photo, PDF, FHIR bundle, HL7 v2 message, audio or text) to one record. Then
it logs what happened from the platform's signed `extraction.completed`
webhooks. A scanner's output folder, or a sync folder from a phone, works
as the inbox.

```sh
pip install ../../sdk/python
export NOEMR_API_URL=http://localhost:8086 NOEMR_API_KEY=nmr_...   # a key with the ingest scope
export NOEMR_PATIENT_ID=...                                         # the record to file into
export NOEMR_WEBHOOK_SECRET=whsec_...                               # optional: from POST /v1/admin/tenants/{id}/webhooks
python intake.py ./inbox
```

How it works:

- **Idempotent.** The upload's `Idempotency-Key` is the file's SHA-256, so
  a restart or a file copied in twice stores one document.
- **Moves files after upload.** A file goes to `inbox/.uploaded/` once the
  API accepts it. A file the API refuses goes to `inbox/.refused/`, with the
  error code logged.
- **Verifies every webhook** with `noemr.webhooks.verify` before reading it.
  It logs only IDs, status and counts. Clinical content never goes to its
  log, the same rule the platform keeps.

With `scripts/dev-up.sh` running locally, the demo record's key and patient
ID are in `.dev/clinic.env`. Register the webhook with
`WEBHOOK_ALLOW_PRIVATE=true` so it can reach `http://localhost:8099/`.
