# Visit summaries and share links

Built from design §3.5. Routes are in [API.md](API.md) and [openapi.json](openapi.json).

## Visit summary

`GET /v1/patients/{id}/visit-summary` returns sections built by code from current facts (`internal/share/summary.go`). No model writes it. The default template has four sections, each with a limit:

| Section | Facts | Limit |
|---|---|---|
| Allergies | `FACT_ALLERGY`, current | 20 |
| Medications | `FACT_MEDICATION`, current and not past `end_date` | 25 |
| Conditions | `FACT_CONDITION`, current | 20 |
| Results | `FACT_LAB` from the last 365 days | 15 |

A fact is current when it is about the patient, is present, has not been superseded, and its status is not resolved, inactive, stopped or completed. Facts about the same item (same drug, condition, allergen or test) are grouped; the latest is shown, and other sources' entries worded differently are listed in `also_recorded`. Absent facts ("NKDA") give `none_known`. A fact marked `needs_review` makes its section `needs_review`. Items past the limit are counted in `more`.

## Share links

1. The owner previews the summary, then calls `POST /v1/patients/{id}/shares` with `expires_at` (at most 30 days ahead), an optional `passcode` (6 characters or more) and `leave_out` (fact IDs). The summary then shows `left_out` as a count, without naming the items.
2. The server builds the summary without those facts, adds the originals of the documents it cites, and encrypts the copy with a fresh 32-byte key. It returns `share_id`, the `key` (base64url) and `open_path` once. It stores the ciphertext and a PBKDF2 hash of the passcode, never the key.
3. The link carries the share ID in the path and the key in the fragment (`#key`), which browsers do not send.
4. `POST /v1/shares/{share_id}/open` takes `passcode` and an optional `viewer_name`, with no sign-in. The server checks the passcode, then the share's grant (expiry, ending, a locked record), writes the access log entry with the viewer's typed name, and returns the encrypted copy.
5. The viewer decrypts it with the key.

A share is a `viewer` grant of scope `summary` to a principal of kind `share_link`. Ending it (`POST .../shares/{share_id}/revocation`) revokes that grant and deletes the copy. Removing a document ends every share whose copy includes it. Deleting the record locks and then erases every share.

Wrong passcodes are counted for the life of the share. After 5, the link answers 410 `SHARE_DISABLED`, even to the right passcode. A missing, expired or ended share answers 404. Opening attempts count against the record's rate limit.

## The copy

```text
"NOEMRS01" | nonce (12 bytes) | AES-256-GCM ciphertext and tag
```

The additional data is `noemr-share/v1|<share_id>`, so a copy opens only under its own share ID. The plaintext is JSON:

```json
{"format": "noemr-share", "version": 1,
 "summary": { "...": "as GET /visit-summary" },
 "documents": [{"source_id": "...", "mime_type": "image/png", "content": "<base64>"}]}
```

`share.OpenCopy` in Go decrypts one. Documents written through the API (with no stored file) have no original to include.

## Not built

- A viewer page that decrypts the copy in the browser. Today a client must call `open` and decrypt.
- QR codes, and the SMART Health Link form with a FHIR summary.
- Templates other than the default.
