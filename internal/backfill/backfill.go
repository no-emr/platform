// Package backfill encrypts platform data stored in plaintext (written
// without a vault): patient identifiers, extraction payloads, facts' wording
// and details, link rationales, and source artifacts.
// It is idempotent and resumable: every step selects only rows still in
// plaintext, so a run interrupted by a KMS or network error can be repeated.
package backfill

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/pkg/db"
	"github.com/no-emr/platform/pkg/storage"
	"github.com/no-emr/platform/pkg/vault"
)

// Report counts what one run converted (IDs and counts only; no content)
type Report struct {
	Tenants     int `json:"tenants"`
	Identifiers int `json:"patient_identifiers"`
	Payloads    int `json:"extraction_payloads"`
	Artifacts   int `json:"artifacts"`
	Facts       int `json:"facts"`
	Links       int `json:"link_rationales"`
	// MissingArtifacts are sources whose legacy object was not found (left untouched)
	MissingArtifacts int `json:"missing_artifacts"`
}

// Run encrypts every tenant's remaining plaintext. store may be nil to skip artifacts.
func Run(ctx context.Context, database db.DB, v *vault.Vault, store storage.Store) (*Report, error) {
	rows, err := database.Query(ctx, `SELECT id::text FROM tenants ORDER BY created_at`)
	if err != nil {
		return nil, fmt.Errorf("list tenants: %w", err)
	}
	var tenants []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		tenants = append(tenants, id)
	}
	rows.Close()
	return RunTenants(ctx, database, v, store, tenants)
}

// RunTenants encrypts the remaining plaintext of the given tenants
func RunTenants(ctx context.Context, database db.DB, v *vault.Vault, store storage.Store, tenants []string) (*Report, error) {
	report := &Report{}
	for _, tenantID := range tenants {
		if err := v.EnsureTenantKeys(ctx, tenantID); err != nil {
			return report, fmt.Errorf("tenant %s: keys: %w", tenantID, err)
		}
		steps := []func(context.Context, db.DB, *vault.Vault, string, *Report) error{
			identifiers, payloads, facts, links,
		}
		for _, step := range steps {
			if err := step(ctx, database, v, tenantID, report); err != nil {
				return report, fmt.Errorf("tenant %s: %w", tenantID, err)
			}
		}
		if store != nil {
			if err := artifacts(ctx, database, vault.NewArtifactStore(store, v), store, tenantID, report); err != nil {
				return report, fmt.Errorf("tenant %s: %w", tenantID, err)
			}
		}
		report.Tenants++
	}
	return report, nil
}

func identifiers(ctx context.Context, database db.DB, v *vault.Vault, tenantID string, r *Report) error {
	rows, err := database.Query(ctx, `SELECT id::text, kind, value FROM patient_identifier
		WHERE tenant_id::text = $1 AND value_hash IS NULL AND value IS NOT NULL`, tenantID)
	if err != nil {
		return fmt.Errorf("list identifiers: %w", err)
	}
	type row struct{ id, kind, value string }
	var all []row
	for rows.Next() {
		var x row
		if err := rows.Scan(&x.id, &x.kind, &x.value); err != nil {
			rows.Close()
			return err
		}
		all = append(all, x)
	}
	rows.Close()
	for _, x := range all {
		// Values written before normalization rules changed are normalized first
		value := x.value
		if norm, err := clinical.NormalizeIdentifier(x.kind, x.value); err == nil {
			value = norm
		}
		hash, err := v.BlindIndex(ctx, tenantID, vault.PurposeIdentifier, clinical.IdentifierIndexValue(x.kind, value))
		if err != nil {
			return err
		}
		enc, err := v.Seal(ctx, tenantID, vault.PurposeIdentifier, clinical.IdentifierRecord(x.kind, hash), []byte(value))
		if err != nil {
			return err
		}
		if _, err := database.Exec(ctx, `UPDATE patient_identifier SET value = NULL, value_hash = $2, value_enc = $3 WHERE id::text = $1`,
			x.id, hash, enc); err != nil {
			return fmt.Errorf("encrypt identifier %s: %w", x.id, err)
		}
		r.Identifiers++
	}
	return nil
}

func payloads(ctx context.Context, database db.DB, v *vault.Vault, tenantID string, r *Report) error {
	rows, err := database.Query(ctx, `SELECT log_id::text, source_id::text, started_at,
		COALESCE(raw_output::text, raw_output_text, ''), COALESCE(summary, '') FROM extraction_log
		WHERE tenant_id::text = $1 AND payload_enc IS NULL
		  AND (raw_output IS NOT NULL OR raw_output_text IS NOT NULL OR summary IS NOT NULL)`, tenantID)
	if err != nil {
		return fmt.Errorf("list extraction logs: %w", err)
	}
	type row struct {
		id, source, raw, summary string
		started                  time.Time
	}
	var all []row
	for rows.Next() {
		var x row
		if err := rows.Scan(&x.id, &x.source, &x.started, &x.raw, &x.summary); err != nil {
			rows.Close()
			return err
		}
		all = append(all, x)
	}
	rows.Close()
	for _, x := range all {
		l, err := ingest.SealPayload(ctx, v, ingest.ExtractionLog{TenantID: tenantID, SourceID: x.source, StartedAt: x.started,
			RawOutput: []byte(x.raw), Summary: x.summary})
		if err != nil {
			return err
		}
		if _, err := database.Exec(ctx, `UPDATE extraction_log SET raw_output = NULL, raw_output_text = NULL, summary = NULL, payload_enc = $2
			WHERE log_id::text = $1`, x.id, l.PayloadEnc); err != nil {
			return fmt.Errorf("encrypt extraction log %s: %w", x.id, err)
		}
		r.Payloads++
	}
	return nil
}

// artifacts re-encrypts objects stored before encryption (key = source ID,
// plaintext) under the tenant prefix, then deletes the plaintext object
func artifacts(ctx context.Context, database db.DB, encrypted *vault.ArtifactStore, raw storage.Store, tenantID string, r *Report) error {
	rows, err := database.Query(ctx, `SELECT id::text, mime_type FROM source_document
		WHERE tenant_id::text = $1 AND storage_uri NOT LIKE 'inline:%' AND storage_uri NOT LIKE '%tenants/' || tenant_id::text || '/%'`, tenantID)
	if err != nil {
		return fmt.Errorf("list sources: %w", err)
	}
	type row struct{ id, mime string }
	var all []row
	for rows.Next() {
		var x row
		if err := rows.Scan(&x.id, &x.mime); err != nil {
			rows.Close()
			return err
		}
		all = append(all, x)
	}
	rows.Close()
	for _, x := range all {
		data, err := raw.Get(ctx, x.id)
		if errors.Is(err, storage.ErrNotFound) {
			r.MissingArtifacts++
			continue
		}
		if err != nil {
			return fmt.Errorf("read artifact %s: %w", x.id, err)
		}
		if vault.IsSealed(data) {
			return fmt.Errorf("artifact %s at a legacy key is already encrypted; refusing to double-encrypt", x.id)
		}
		uri, err := encrypted.Put(ctx, tenantID, x.id, data, x.mime)
		clear(data)
		if err != nil {
			return fmt.Errorf("encrypt artifact %s: %w", x.id, err)
		}
		if _, err := database.Exec(ctx, `UPDATE source_document SET storage_uri = $2 WHERE id::text = $1`, x.id, uri); err != nil {
			return fmt.Errorf("record artifact %s: %w", x.id, err)
		}
		if err := raw.Delete(ctx, x.id); err != nil {
			return fmt.Errorf("delete plaintext artifact %s: %w", x.id, err)
		}
		r.Artifacts++
	}
	return nil
}

// Remaining counts rows still in plaintext, for verification after a run
func Remaining(ctx context.Context, database db.DB) (map[string]int, error) {
	queries := map[string]string{
		"patient_identifiers": `SELECT COUNT(*) FROM patient_identifier WHERE value IS NOT NULL`,
		"extraction_payloads": `SELECT COUNT(*) FROM extraction_log WHERE raw_output IS NOT NULL OR raw_output_text IS NOT NULL OR summary IS NOT NULL`,
		"artifacts":           `SELECT COUNT(*) FROM source_document WHERE storage_uri NOT LIKE 'inline:%' AND storage_uri NOT LIKE '%tenants/' || tenant_id::text || '/%'`,
		"facts":               `SELECT COUNT(*) FROM patient_fact WHERE raw_name_enc IS NULL`,
		"link_rationales":     `SELECT COUNT(*) FROM fact_link WHERE rationale IS NOT NULL`,
	}
	out := map[string]int{}
	for name, q := range queries {
		var n int
		if err := database.QueryRow(ctx, q).Scan(&n); err != nil {
			if strings.Contains(err.Error(), "does not exist") {
				continue
			}
			return nil, fmt.Errorf("count %s: %w", name, err)
		}
		out[name] = n
	}
	return out, nil
}

// facts seals the wording and details of facts written before they were
// encrypted, and fills their grouping key and end date. The fact rows stay
// append-only: the trigger allows this one fill of empty columns and nothing else.
//
// It runs between migrations 011 and 012; once 012 has dropped the clear
// columns there is nothing left to convert.
func facts(ctx context.Context, database db.DB, v *vault.Vault, tenantID string, r *Report) error {
	var clear bool
	if err := database.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'patient_fact' AND column_name = 'raw_name')`).Scan(&clear); err != nil {
		return fmt.Errorf("check fact columns: %w", err)
	}
	if !clear {
		return nil
	}
	for {
		rows, err := database.Query(ctx, `SELECT fact_id::text, fact_type, raw_name, data::text FROM patient_fact
			WHERE tenant_id::text = $1 AND raw_name_enc IS NULL ORDER BY fact_id LIMIT 500`, tenantID)
		if err != nil {
			return fmt.Errorf("list facts: %w", err)
		}
		type row struct{ id, factType, rawName, data string }
		var batch []row
		for rows.Next() {
			var x row
			if err := rows.Scan(&x.id, &x.factType, &x.rawName, &x.data); err != nil {
				rows.Close()
				return err
			}
			batch = append(batch, x)
		}
		rows.Close()
		if len(batch) == 0 {
			return nil
		}
		for _, x := range batch {
			sealed, err := clinical.SealFact(ctx, v, tenantID, x.id, x.factType, x.rawName, []byte(x.data))
			if err != nil {
				return fmt.Errorf("fact %s: %w", x.id, err)
			}
			if _, err := database.Exec(ctx, `UPDATE patient_fact
				SET raw_name_enc = $2, data_enc = $3, group_key = NULLIF($4, ''), end_date = $5
				WHERE fact_id::text = $1 AND raw_name_enc IS NULL`,
				x.id, sealed.RawName, sealed.Data, sealed.GroupKey, sealed.EndDate); err != nil {
				return fmt.Errorf("encrypt fact %s: %w", x.id, err)
			}
			r.Facts++
		}
	}
}

// links seals the rationale of links written before it was encrypted and
// clears the plain copy. The link rows stay append-only: the trigger allows
// this one move and nothing else.
//
// It runs between migrations 019 and 020; once 020 has dropped the clear
// column there is nothing left to convert.
func links(ctx context.Context, database db.DB, v *vault.Vault, tenantID string, r *Report) error {
	var clear bool
	if err := database.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'fact_link' AND column_name = 'rationale')`).Scan(&clear); err != nil {
		return fmt.Errorf("check link columns: %w", err)
	}
	if !clear {
		return nil
	}
	for {
		rows, err := database.Query(ctx, `SELECT link_id::text, rationale FROM fact_link
			WHERE tenant_id::text = $1 AND rationale IS NOT NULL ORDER BY link_id LIMIT 500`, tenantID)
		if err != nil {
			return fmt.Errorf("list links: %w", err)
		}
		type row struct{ id, rationale string }
		var batch []row
		for rows.Next() {
			var x row
			if err := rows.Scan(&x.id, &x.rationale); err != nil {
				rows.Close()
				return err
			}
			batch = append(batch, x)
		}
		rows.Close()
		if len(batch) == 0 {
			return nil
		}
		for _, x := range batch {
			enc, err := v.Seal(ctx, tenantID, vault.PurposeFact, clinical.RationaleRecord(x.id), []byte(x.rationale))
			if err != nil {
				return fmt.Errorf("link %s: %w", x.id, err)
			}
			if _, err := database.Exec(ctx, `UPDATE fact_link SET rationale = NULL, rationale_enc = $2
				WHERE link_id::text = $1 AND rationale IS NOT NULL`, x.id, enc); err != nil {
				return fmt.Errorf("encrypt link %s: %w", x.id, err)
			}
			r.Links++
		}
	}
}
