package export

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/no-emr/platform/internal/access"
	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/inbox"
	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/pkg/db"
	"github.com/no-emr/platform/pkg/models"
	"github.com/no-emr/platform/pkg/vault"
)

// ErrCollision is an archive whose IDs this host already holds, such as the
// record it was exported from
var ErrCollision = errors.New("this host already holds records with the archive's IDs; import onto another host, or delete the original first")

// Records creates and discards personal records (implemented by tenant.Service)
type Records interface {
	CreateRecord(ctx context.Context) (*models.Tenant, error)
	DiscardRecord(ctx context.Context, tenantID string) error
}

// Owners decides who may own the restored record (implemented by access.Service)
type Owners interface {
	MayOwnNew(ctx context.Context, caller access.Caller) error
	AdoptImported(ctx context.Context, caller access.Caller, tenantID, patientID string) (*access.RecordAccess, error)
}

// TenantArtifacts also removes every file of a record (implemented by vault.ArtifactStore)
type TenantArtifacts interface {
	Artifacts
	DeleteTenant(ctx context.Context, tenantID string, legacyIDs []string) error
}

// Importer restores archives as new records
type Importer struct {
	db        db.DB
	keys      Keys
	artifacts TenantArtifacts
	records   Records
	owners    Owners
	maxBytes  int64
}

// NewImporter creates an importer; maxBytes bounds an archive's unpacked size
func NewImporter(database db.DB, keys Keys, artifacts TenantArtifacts, records Records, owners Owners, maxBytes int64) *Importer {
	return &Importer{db: database, keys: keys, artifacts: artifacts, records: records, owners: owners, maxBytes: maxBytes}
}

// Imported is the restored record
type Imported struct {
	*access.RecordAccess
	Facts     int `json:"facts"`
	Documents int `json:"documents"`
}

// idColumns are the primary keys an import keeps, by table
var idColumns = map[string]string{
	"patient": "id", "patient_identifier": "id", "source_document": "id", "extraction_log": "log_id",
	"patient_fact": "fact_id", "fact_link": "link_id", "document_tombstone": "source_id",
	"document_hold": "id", "fact_review": "id",
}

// historyKinds maps exported access tables to imported_history kinds
var historyKinds = map[string]string{"access_grant": "grant", "grant_revocation": "grant_revocation", "access_log": "access_log"}

// Import restores an archive (decrypted with passphrase if it is locked) as a
// new personal record owned by the caller, under new keys. Facts, documents
// and links keep their IDs; old grants arrive as history only.
func (im *Importer) Import(ctx context.Context, caller access.Caller, archive []byte, passphrase string) (*Imported, error) {
	if Locked(archive) {
		var err error
		if archive, err = Unlock(archive, passphrase); err != nil {
			return nil, &ValidationError{err.Error()}
		}
	}
	c, err := Read(archive, im.maxBytes)
	if err != nil {
		return nil, err
	}
	patients := c.Rows["patient"]
	if c.Manifest.Record.Kind != string(models.OrgIndividual) || len(patients) != 1 || fmt.Sprint(patients[0]["id"]) != c.Manifest.Record.PatientID {
		return nil, &ValidationError{"the archive is not one personal record"}
	}
	if err := im.owners.MayOwnNew(ctx, caller); err != nil {
		return nil, err
	}
	if err := im.checkCollisions(ctx, c); err != nil {
		return nil, err
	}

	t, err := im.records.CreateRecord(ctx)
	if err != nil {
		return nil, fmt.Errorf("create record: %w", err)
	}
	out, err := im.restore(ctx, caller, t.ID, c)
	if err != nil {
		// Nothing was committed, so the empty record and its files can go
		if derr := im.artifacts.DeleteTenant(ctx, t.ID, nil); derr != nil {
			return nil, fmt.Errorf("import: %w (and removing its files failed: %v)", err, derr)
		}
		if derr := im.records.DiscardRecord(ctx, t.ID); derr != nil {
			return nil, fmt.Errorf("import: %w (and removing the record failed: %v)", err, derr)
		}
		return nil, err
	}
	return out, nil
}

// checkCollisions refuses an archive with an ID this host already holds. It
// runs as the schema owner, across all records, because IDs are unique per host.
func (im *Importer) checkCollisions(ctx context.Context, c *Contents) error {
	for table, col := range idColumns {
		var ids []string
		for _, r := range c.Rows[table] {
			ids = append(ids, fmt.Sprint(r[col]))
		}
		if len(ids) == 0 {
			continue
		}
		var exists bool
		if err := im.db.QueryRow(ctx, fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s WHERE %s::text = ANY($1))`, table, col), ids).Scan(&exists); err != nil {
			return fmt.Errorf("check %s IDs: %w", table, err)
		}
		if exists {
			return ErrCollision
		}
	}
	return nil
}

func (im *Importer) restore(ctx context.Context, caller access.Caller, tenantID string, c *Contents) (*Imported, error) {
	// Files first, under the new keys; then every row in one transaction
	for _, d := range c.Rows["source_document"] {
		file, _ := d["file"].(string)
		delete(d, "file")
		if file == "" {
			if uri, _ := d["storage_uri"].(string); !strings.HasPrefix(uri, "inline:") {
				return nil, &ValidationError{fmt.Sprintf("document %v has neither a file nor an inline source", d["id"])}
			}
			continue
		}
		content, ok := c.Documents[file]
		if !ok || file != documentsDir+fmt.Sprint(d["id"]) {
			return nil, &ValidationError{fmt.Sprintf("document %v's file is missing", d["id"])}
		}
		uri, err := im.artifacts.Put(ctx, tenantID, fmt.Sprint(d["id"]), content, fmt.Sprint(d["mime_type"]))
		if err != nil {
			return nil, fmt.Errorf("store document: %w", err)
		}
		d["storage_uri"] = uri
	}
	for _, d := range c.Rows["patient"] {
		if name, _ := d["name"].(string); name != "" {
			enc, err := im.keys.Seal(ctx, tenantID, vault.PurposeIdentifier, inbox.NameRecord(fmt.Sprint(d["id"])), []byte(name))
			if err != nil {
				return nil, fmt.Errorf("seal name: %w", err)
			}
			d["name_enc"] = hexBytes(enc)
		}
		delete(d, "name")
	}
	for _, d := range c.Rows["patient_identifier"] {
		if err := im.sealIdentifier(ctx, tenantID, d); err != nil {
			return nil, err
		}
	}
	for _, d := range c.Rows["extraction_log"] {
		if err := im.sealExtraction(ctx, tenantID, d); err != nil {
			return nil, err
		}
	}
	for _, d := range c.Rows["patient_fact"] {
		if err := im.sealFact(ctx, tenantID, d); err != nil {
			return nil, err
		}
	}
	for _, d := range c.Rows["fact_link"] {
		rationale, _ := d["rationale"].(string)
		enc, err := clinical.SealRationale(ctx, im.keys, tenantID, fmt.Sprint(d["link_id"]), rationale)
		if err != nil {
			return nil, fmt.Errorf("link %v: %w", d["link_id"], err)
		}
		delete(d, "rationale")
		if enc != nil {
			d["rationale_enc"] = hexBytes(enc)
		}
	}

	err := im.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		for _, t := range tables {
			kind, history := historyKinds[t.name]
			for _, d := range c.Rows[t.name] {
				var err error
				switch {
				case history:
					err = insertHistory(ctx, tx, tenantID, kind, d)
				case t.name == "imported_history":
					err = insertHistory(ctx, tx, tenantID, fmt.Sprint(d["kind"]), asRow(d["entry"]))
				default:
					d["tenant_id"] = tenantID
					err = insertRow(ctx, tx, t.name, d)
				}
				if err != nil {
					return fmt.Errorf("restore %s: %w", t.name, err)
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	rec, err := im.owners.AdoptImported(ctx, caller, tenantID, fmt.Sprint(c.Rows["patient"][0]["id"]))
	if err != nil {
		return nil, err
	}
	return &Imported{RecordAccess: rec, Facts: len(c.Rows["patient_fact"]), Documents: len(c.Rows["source_document"])}, nil
}

func asRow(v interface{}) map[string]interface{} {
	m, _ := v.(map[string]interface{})
	return m
}

// insertRow writes one row from its JSON form; columns the archive does not
// carry take their defaults, and keys that are not columns are ignored
func insertRow(ctx context.Context, tx db.Tx, table string, d map[string]interface{}) error {
	body, err := json.Marshal(d)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, fmt.Sprintf(`INSERT INTO %[1]s SELECT * FROM jsonb_populate_record(NULL::%[1]s, $1::jsonb)`, table), string(body))
	return err
}

func insertHistory(ctx context.Context, tx db.Tx, tenantID, kind string, entry map[string]interface{}) error {
	if _, ok := map[string]bool{"grant": true, "grant_revocation": true, "access_log": true}[kind]; !ok || entry == nil {
		return &ValidationError{"imported history has an unknown entry"}
	}
	body, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO imported_history (tenant_id, kind, entry) VALUES ($1, $2, $3::jsonb)`, tenantID, kind, string(body))
	return err
}

func hexBytes(b []byte) string { return `\x` + hex.EncodeToString(b) }

func (im *Importer) sealIdentifier(ctx context.Context, tenantID string, d map[string]interface{}) error {
	value, _ := d["value"].(string)
	kind, _ := d["kind"].(string)
	if value == "" {
		return &ValidationError{fmt.Sprintf("identifier %v has no value", d["id"])}
	}
	hash, err := im.keys.BlindIndex(ctx, tenantID, vault.PurposeIdentifier, clinical.IdentifierIndexValue(kind, value))
	if err != nil {
		return fmt.Errorf("index identifier: %w", err)
	}
	enc, err := im.keys.Seal(ctx, tenantID, vault.PurposeIdentifier, clinical.IdentifierRecord(kind, hash), []byte(value))
	if err != nil {
		return fmt.Errorf("seal identifier: %w", err)
	}
	d["value"], d["value_hash"], d["value_enc"] = nil, hash, hexBytes(enc)
	return nil
}

func (im *Importer) sealExtraction(ctx context.Context, tenantID string, d map[string]interface{}) error {
	output, _ := d["raw_output_text"].(string)
	if raw, ok := d["raw_output"]; ok && raw != nil && output == "" {
		b, err := json.Marshal(raw)
		if err != nil {
			return err
		}
		output = string(b)
	}
	summary, _ := d["summary"].(string)
	d["raw_output"], d["raw_output_text"], d["summary"] = nil, nil, nil
	if output == "" && summary == "" {
		return nil
	}
	started, err := time.Parse(time.RFC3339Nano, fmt.Sprint(d["started_at"]))
	if err != nil {
		return &ValidationError{fmt.Sprintf("extraction %v has no valid started_at", d["log_id"])}
	}
	sealed, err := ingest.SealPayload(ctx, im.keys, ingest.ExtractionLog{TenantID: tenantID, SourceID: fmt.Sprint(d["source_id"]),
		StartedAt: started, RawOutput: []byte(output), Summary: summary})
	if err != nil {
		return err
	}
	d["payload_enc"] = hexBytes(sealed.PayloadEnc)
	return nil
}

func (im *Importer) sealFact(ctx context.Context, tenantID string, d map[string]interface{}) error {
	id := fmt.Sprint(d["fact_id"])
	raw, _ := d["raw_name"].(string)
	if raw == "" {
		return &ValidationError{fmt.Sprintf("fact %s has no raw_name", id)}
	}
	data, err := json.Marshal(d["data"])
	if err != nil {
		return err
	}
	if d["data"] == nil {
		data = []byte("{}")
	}
	sealed, err := clinical.SealFact(ctx, im.keys, tenantID, id, fmt.Sprint(d["fact_type"]), raw, data)
	if err != nil {
		return fmt.Errorf("seal fact %s: %w", id, err)
	}
	delete(d, "raw_name")
	delete(d, "data")
	d["raw_name_enc"], d["data_enc"] = hexBytes(sealed.RawName), hexBytes(sealed.Data)
	if sealed.GroupKey != "" {
		d["group_key"] = sealed.GroupKey
	}
	if sealed.EndDate != nil {
		d["end_date"] = sealed.EndDate.Format("2006-01-02")
	}
	return nil
}
