# The Fact Envelope

NoEMR stores what a source actually said, not what a schema wanted. Each fact's `data` is free-form JSON per fact type. What makes the store a system rather than a bucket is a thin **envelope**: a few fields every fact must carry, plus a short list of fact types whose payload is checked because errors in them harm patients.

The envelope is enforced in three places:
- **Code:** `internal/clinical/envelope.go`, `units.go` and `safety.go`, applied by `clinical.Prepare`.
- **Database:** columns and CHECK constraints from `migrations/005_patient_facts.sql`.
- **Tests:** `internal/clinical/envelope_test.go` and `tests/integration/envelope_test.go`.

When this document and the code disagree, the code is a bug.

The envelope is the **canonical fact model**: the shape of a fact. What its tags and links mean is defined by the **tag ontology** (`ontology/canonical-tags.md`). How the two fit together: [design, section 6](../design.md#6-ontology-and-graph).

## 1. Invariants (every fact)

| # | Invariant | Column(s) | Enforced by |
|---|-----------|-----------|-------------|
| 1 | **Verbatim source.** `raw_name` is the original wording, in the original language. `source_id` points to the stored artifact (photo, PDF, audio, message). The raw text is the truth: tags and normalized values never override it. | `raw_name_enc NOT NULL` (sealed, see `docs/security/ENCRYPTION.md`), `source_id` FK | Prepare rejects an empty `raw_name`. Artifacts are kept in object storage (§5). |
| 2 | **Bitemporal time.** `ts` is when the fact was clinically true. `created_at` is when NoEMR recorded it. `ts_source` says where `ts` came from: `stated` (a date for the fact itself), `document` (the date printed on the document) or `received` (no date in the source, so the time NoEMR received it). | `ts`, `created_at`, `ts_source` | CHECK on `ts_source`. Undated facts are marked, never given a guessed date. |
| 3 | **Polarity.** `assertion` is one of `present`, `absent`, `possible`, `unknown`. It is a field, not a tag. | `assertion NOT NULL` | CHECK. Prepare **rejects** a fact whose polarity is missing or contradictory (§2). |
| 4 | **Subject.** `subject` is `patient` or `family`. Family history never enters the patient's current state. | `subject` | CHECK. Derived from family tags or fields when omitted. |
| 5 | **Clinical status.** Medications are `active`, `stopped`, `on_hold`, `completed` or `unknown`. Conditions are `active`, `resolved`, `remission` or `unknown`. Allergies are `active`, `resolved` or `unknown`. Other fact types have no status. What is "current" is computed in views, never stored as a flag. | `clinical_status` | CHECK per fact type. |
| 6 | **Provenance and confidence.** The fact records which pipeline and model asserted it, under which versions (pipeline, ontology, prompt), which credential wrote it, and its position in the source. Confidence is required and is never inferred later. | `pipeline_version`, `extraction_model`, `ontology_version`, `recorded_by`, `local_id`, `source_index`, `confidence NOT NULL`; `extraction_log.prompt_version` and `raw_output` | NOT NULL and range CHECK on confidence. |
| 7 | **Append-only with supersession.** Rows are never updated. A correction is a new row with `supersedes_fact_id`; links follow it to the new version. | `supersedes_fact_id` | No UPDATE grant for `noemr_app`, plus a trigger. |
| 8 | **Units verbatim and normalized.** Labs and vitals keep the value and unit as written (`value_num`, `unit_raw`). Code adds `value_norm` and `unit_norm` (UCUM) from a fixed table. A model never converts units. An unrecognized unit means no normalized value, never a guess. A decimal comma ("7,2") is not parsed. | `value_num`, `unit_raw`, `value_norm`, `unit_norm`, `analyte` | `units.go`. CHECK: a normalized value requires a raw value and unit. |

## 2. Polarity rules

These are the rules for the most dangerous extraction failure. "No chest pain" read as chest pain puts a symptom the patient does not have into their record.

- **Order of precedence.** An explicit `assertion` wins. Otherwise a legacy `data.present` boolean is used for symptoms. Otherwise the `ASSERT_*` tags decide.
  - `ASSERT_NEGATED` means `absent`.
  - `ASSERT_SUSPECTED`, `ASSERT_RULE_OUT` and `ASSERT_RISK_FOR` mean `possible`.
  - `ASSERT_UNKNOWN` means `unknown`.
  - `ASSERT_PRESENT`, `ASSERT_HISTORY_OF`, `ASSERT_RESOLVED`, `ASSERT_STABLE`, `ASSERT_IMPROVING`, `ASSERT_WORSENING` and `ASSERT_FAMILY_HISTORY` mean `present`.
- **Contradictions are rejected.** Tags that disagree (for example `ASSERT_PRESENT` with `ASSERT_NEGATED`), or a field that contradicts the tags, reject the fact.
- **No default to present.** A fact without polarity is rejected; it is never assumed present. The only exception is measurement-type facts (`FACT_LAB`, `FACT_VITAL`, `FACT_ENCOUNTER`, `FACT_INSTRUCTION`): they record that something was measured or happened and have no polarity.
- **Tags stay consistent.** Stored facts always carry an `ASSERT_*` tag that agrees with `assertion`, so tag search and the field never diverge.
- **Absent facts stay out of current state.** They are excluded from views and default queries, and are returned by `get_facts(assertions=["absent"])` or `include_negated`.
- **"No known allergies" is a fact.** It is a `FACT_ALLERGY` with assertion `absent`. `get_patient_summary` reports `allergy_status`:
  - `recorded`: at least one current allergy.
  - `none_known`: the latest allergy statement is a negative.
  - `not_recorded`: nobody has asked. This is not evidence of no allergies.

## 3. Safety-critical minimum

These fact types are checked even though `data` is otherwise free-form. Each failed rule adds a stable reason code to `review_reasons` and sets `needs_review`.

| Facts | Rule | Reason code |
|-------|------|-------------|
| `FACT_ALLERGY`, assertion present | `data.allergen` is present | `allergy_missing_allergen` |
| | `data.reaction` is present; `"unknown"` is an accepted answer | `allergy_missing_reaction` |
| High-alert medication: anticoagulants, insulin, opioids (not antagonists), digitalis, lithium, chemotherapy, antimetabolites, sulfonylureas. Present and not stopped or completed. | A drug name | `high_alert_medication_missing_name` |
| | `dose_value` and `dose_unit`, or `dose_text` (e.g. "sliding scale"), or an explicit `dose_unknown: true` | `high_alert_medication_missing_dose` |
| | On a document, `dose_unknown: true` is flagged too; a strict write may state it | `high_alert_medication_dose_unknown` |
| Renal-function labs (creatinine, eGFR, urea, BUN) | A numeric value | `renal_function_value_not_numeric` |
| Safety labs (glucose, potassium, sodium, haemoglobin, HbA1c, INR, and the renal analytes) | A recognized unit | `safety_lab_unit_unrecognized` |
| | A value that is a number | `safety_lab_value_not_numeric` |
| Pregnancy status (`DEMO_PREGNANCY_STATUS`, `LAB_PREGNANCY`) | A stated or document date: pregnancy status expires | `pregnancy_status_undated` |
| Any medication, present and not stopped or completed | Confidence ≥ 0.7: a misread drug name is a different drug | `safety_fact_low_confidence` |
| | On a document, `data.drug_unlisted: true` ("taking treatment", no drug named) is flagged; a strict write may state it | `medication_not_named` |
| `FACT_INSTRUCTION` | Confidence ≥ 0.7: a misread follow-up period is acted on | `safety_fact_low_confidence` |
| Any of the other facts above | Confidence ≥ 0.5 | `safety_fact_low_confidence` |

The two write paths handle a failure differently:
- **Extraction (documents)** stores the fact with `needs_review`. Dropping it would lose the only copy of a handwritten allergy.
- **Strict writes (API `POST /facts`, MCP write tools)** refuse it with 422 / `INVALID_FACT` and the reason codes, because the caller can supply the missing field.

Flagged facts stay in the current-state views: an unverified warfarin is still a current medication.
- `get_patient_summary` lists flagged facts in `needs_review`.
- The document summary says an item needs to be confirmed by a doctor.
- `extraction_log.facts_needs_review` counts them per document.

## 4. Codes are optional enrichment

- **Codes are never required at ingest.** A fact keeps any code its source printed in `external_codes`. The free systems are ATC, ICD-11, ICD-10 and LOINC; licensed ones (SNOMED CT, RxNorm) are kept only when the source already has them.
- **Drug identity across countries is the INN** (`data.drug_name_inn`), alongside the name as written (`data.drug_name_raw`). The current-medications view groups by INN when it is known.
- **Tags map outward on demand.** `canonical_tag_code` (seeded from the "Code Mappings" table in `ontology/canonical-tags.md`) maps tags to ATC, ICD-11 and LOINC, with `match` (exact or broader) and `verified`.
  - Every shipped row is `verified = false` until checked against the publisher's browser. Do not use unverified rows for statutory reporting.
  - `list_tags` returns the mappings.

## 5. Records, identity and residency

- **The source artifact is the legal record.** Facts are an index over it. Artifacts (`source_document`, object storage) are not deleted on their own. Deletion happens only through a documented legal process, and it removes the artifact and its facts together. Built today: deleting a whole organization (`DELETE /v1/admin/tenants/{id}`). Erasing a single patient is not built.
- **Phone identifiers are stored in E.164 form** (`+<country><number>`; a CHECK constraint and `clinical.NormalizePhone`).
  - A number with `+` or `00` is international.
  - A bare-digit number is taken to include its country code, as some messaging senders provide it.
  - National-format numbers are refused rather than guessed.
  - Patients are matched only on exact identifiers. They are never merged automatically.
- **Identifiers are kept out of facts and encrypted in the identity vault.** Identifying data fields are dropped and identifying text is redacted at ingest. Identifiers, model output and artifacts are encrypted per tenant ([docs/security/ENCRYPTION.md](../security/ENCRYPTION.md)).
- **Data residency** (India DPDP, Brazil LGPD, Nigeria NDPR, Kenya DPA, and US HIPAA where it applies) is a deployment setting, not a data-model one: the database, object storage and model provider must all be in the required jurisdiction.

## 6. Changing the envelope

The envelope changes only through a migration, an update to this document and tests, all in the same change. The type-specific `data` schemas (base prompt §10.2) can grow without a migration.
