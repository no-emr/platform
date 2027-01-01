package export

// table is one database table in the archive: one JSON object per row, its
// columns as stored, with the record's own ciphertext opened and host-only
// columns removed
type table struct {
	name string
	file string
	// query selects to_jsonb rows of the record, ordered; $1 is the tenant
	query string
	// drop lists columns that belong to this host (ciphertext, blind indexes,
	// storage locations), restored or recomputed on import
	drop []string
}

// tables are exported in this order, and imported in it (parents first)
var tables = []table{
	{name: "patient", file: "patient.jsonl",
		query: `SELECT to_jsonb(t) FROM patient t WHERE tenant_id = $1 ORDER BY created_at, id`,
		drop:  []string{"name_enc"}},
	{name: "patient_identifier", file: "identifiers.jsonl",
		query: `SELECT to_jsonb(t) FROM patient_identifier t WHERE tenant_id = $1 ORDER BY created_at, id`,
		drop:  []string{"value_hash", "value_enc"}},
	{name: "source_document", file: "documents.jsonl",
		query: `SELECT to_jsonb(t) FROM source_document t WHERE tenant_id = $1 ORDER BY received_at, id`},
	{name: "document_hold", file: "holds.jsonl",
		query: `SELECT to_jsonb(t) FROM document_hold t WHERE tenant_id = $1 ORDER BY held_at, id`},
	{name: "hold_release", file: "hold-releases.jsonl",
		query: `SELECT to_jsonb(t) FROM hold_release t WHERE tenant_id = $1 ORDER BY released_at, hold_id`},
	{name: "document_tombstone", file: "removed-documents.jsonl",
		query: `SELECT to_jsonb(t) FROM document_tombstone t WHERE tenant_id = $1 ORDER BY removed_at, source_id`},
	{name: "extraction_log", file: "extractions.jsonl",
		query: `SELECT to_jsonb(t) FROM extraction_log t WHERE tenant_id = $1 ORDER BY started_at, log_id`,
		drop:  []string{"payload_enc"}},
	{name: "patient_fact", file: "facts.jsonl",
		query: `SELECT to_jsonb(t) FROM patient_fact t WHERE tenant_id = $1 ORDER BY created_at, fact_id`,
		drop:  []string{"raw_name_enc", "data_enc", "group_key", "end_date"}},
	{name: "fact_review", file: "reviews.jsonl",
		query: `SELECT to_jsonb(t) FROM fact_review t WHERE tenant_id = $1 ORDER BY reviewed_at, id`},
	{name: "fact_link", file: "links.jsonl",
		query: `SELECT to_jsonb(t) FROM fact_link t WHERE tenant_id = $1 ORDER BY created_at, link_id`,
		drop:  []string{"rationale_enc"}},
	{name: "access_grant", file: "grants.jsonl",
		query: `SELECT to_jsonb(t) FROM access_grant t WHERE tenant_id = $1 ORDER BY created_at, id`},
	{name: "grant_revocation", file: "grant-revocations.jsonl",
		query: `SELECT to_jsonb(t) FROM grant_revocation t WHERE tenant_id = $1 ORDER BY revoked_at, grant_id`},
	{name: "access_log", file: "access-log.jsonl",
		query: `SELECT to_jsonb(t) FROM access_log t WHERE tenant_id = $1 ORDER BY at, id`},
	{name: "imported_history", file: "imported-history.jsonl",
		query: `SELECT to_jsonb(t) FROM imported_history t WHERE tenant_id = $1 ORDER BY imported_at, id`},
}

// Excluded lists the tenant tables left out of an export, and why. A test
// fails when a table that holds tenant_id is in neither list.
var Excluded = map[string]string{
	"tenants":          "the host's entry for the record; its kind is in manifest.json",
	"tenant_key":       "this host's wrapped data keys; an import gets new keys",
	"api_key":          "hashes of this host's system keys (secrets)",
	"claim_invitation": "one-time claim secrets",
	"webhook":          "the operator's delivery settings and signing secret",
	"webhook_delivery": "events waiting for delivery to this host's webhooks",
	"event_outbox":     "events waiting to be published (IDs only)",
	"tenant_usage":     "rate-limit counters",
	"record_export":    "the exports themselves",
	"record_deletion":  "a pending deletion locks the record, so none is exported",
	"share":            "share copies are encrypted with keys only their links hold; each share's grant is in grants.jsonl",
	"share_source":     "which documents a share copy holds (see share)",
	"share_failure":    "wrong passcodes for a share link (see share)",
}

// Tables lists the database tables an export contains
func Tables() []string {
	out := make([]string, len(tables))
	for i, t := range tables {
		out[i] = t.name
	}
	return out
}
