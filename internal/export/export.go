// Package export writes a record to one archive that holds everything in it,
// and reads such an archive back (docs/data-model/EXPORT.md).
package export

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/inbox"
	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/pkg/db"
	"github.com/no-emr/platform/pkg/vault"
)

// Format names the archive format; FormatVersion changes when a reader would
// need new code
const (
	Format        = "noemr-export"
	FormatVersion = 1
	manifestFile  = "manifest.json"
	summaryFile   = "summary.html"
	documentsDir  = "documents/"
)

// Errors a caller maps to responses
var (
	ErrNotFound    = errors.New("export not found")
	ErrNotPersonal = errors.New("only personal records are exported; a provider exports through its own systems")
)

// Keys seals and opens the record's data (implemented by vault.Vault)
type Keys interface {
	Seal(ctx context.Context, tenantID, purpose, recordID string, plaintext []byte) ([]byte, error)
	Open(ctx context.Context, tenantID, purpose, recordID string, ciphertext []byte) ([]byte, error)
	BlindIndex(ctx context.Context, tenantID, purpose, value string) (string, error)
}

// Artifacts stores a record's files encrypted (implemented by vault.ArtifactStore)
type Artifacts interface {
	Put(ctx context.Context, tenantID, objectID string, data []byte, contentType string) (string, error)
	Get(ctx context.Context, tenantID, objectID string) ([]byte, error)
	Delete(ctx context.Context, tenantID, objectID string) error
}

// Service builds, keeps and returns exports
type Service struct {
	db              db.DB
	keys            Keys
	artifacts       Artifacts
	ontologyVersion string
	ttl             time.Duration
	now             func() time.Time
}

// New creates the export service. Exports are kept for ttl, then removed.
func New(database db.DB, keys Keys, artifacts Artifacts, ontologyVersion string, ttl time.Duration) *Service {
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	return &Service{db: database, keys: keys, artifacts: artifacts, ontologyVersion: ontologyVersion, ttl: ttl, now: time.Now}
}

// Export describes a stored archive
type Export struct {
	ID        string    `json:"export_id"`
	PatientID string    `json:"patient_id"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
	SizeBytes int64     `json:"size_bytes"`
	SHA256    string    `json:"sha256"`
	Encrypted bool      `json:"encrypted"`
}

// FileName is the name to save the archive under
func (e *Export) FileName() string {
	name := "noemr-export-" + e.CreatedAt.UTC().Format("2006-01-02") + ".zip"
	if e.Encrypted {
		name += encryptedSuffix
	}
	return name
}

// Manifest is manifest.json
type Manifest struct {
	Format          string            `json:"format"`
	FormatVersion   int               `json:"format_version"`
	SchemaVersion   int               `json:"schema_version"`
	OntologyVersion string            `json:"ontology_version,omitempty"`
	ExportedAt      time.Time         `json:"exported_at"`
	Record          ManifestRecord    `json:"record"`
	Tables          map[string]string `json:"tables"`
	Files           map[string]File   `json:"files"`
}

// ManifestRecord says whose record this is, by ID only
type ManifestRecord struct {
	Kind      string `json:"kind"`
	PatientID string `json:"patient_id"`
}

// File is a file's size and SHA-256
type File struct {
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// Create builds the record's archive, encrypts it with the passphrase when one
// is given, and keeps it under the record's keys until it expires
func (s *Service) Create(ctx context.Context, tenantID, patientID, requestedBy, passphrase string) (*Export, error) {
	if passphrase != "" {
		if err := CheckPassphrase(passphrase); err != nil {
			return nil, &ValidationError{err.Error()}
		}
	}
	if err := s.removeExpired(ctx, tenantID); err != nil {
		return nil, err
	}
	archive, err := s.Archive(ctx, tenantID, patientID)
	if err != nil {
		return nil, err
	}
	if passphrase != "" {
		if archive, err = Lock(archive, passphrase); err != nil {
			return nil, fmt.Errorf("encrypt export: %w", err)
		}
	}
	sum := sha256.Sum256(archive)
	now := s.now().UTC().Truncate(time.Microsecond)
	e := &Export{ID: uuid.NewString(), PatientID: patientID, CreatedAt: now, ExpiresAt: now.Add(s.ttl),
		SizeBytes: int64(len(archive)), SHA256: hex.EncodeToString(sum[:]), Encrypted: passphrase != ""}
	if _, err := s.artifacts.Put(ctx, tenantID, objectID(e.ID), archive, "application/zip"); err != nil {
		return nil, fmt.Errorf("store export: %w", err)
	}
	err = s.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO record_export (id, tenant_id, patient_id, requested_by, created_at, expires_at, size_bytes, sha256, encrypted)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			e.ID, tenantID, patientID, requestedBy, e.CreatedAt, e.ExpiresAt, e.SizeBytes, e.SHA256, e.Encrypted)
		return err
	})
	if err != nil {
		_ = s.artifacts.Delete(ctx, tenantID, objectID(e.ID))
		return nil, fmt.Errorf("record export: %w", err)
	}
	return e, nil
}

// Download returns a stored export that has not expired
func (s *Service) Download(ctx context.Context, tenantID, patientID, exportID string) (*Export, []byte, error) {
	if _, err := uuid.Parse(exportID); err != nil {
		return nil, nil, ErrNotFound
	}
	e := &Export{}
	err := s.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT id::text, patient_id::text, created_at, expires_at, size_bytes, sha256, encrypted
			FROM record_export WHERE tenant_id = $1 AND patient_id = $2 AND id = $3 AND expires_at > $4`,
			tenantID, patientID, exportID, s.now()).
			Scan(&e.ID, &e.PatientID, &e.CreatedAt, &e.ExpiresAt, &e.SizeBytes, &e.SHA256, &e.Encrypted)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, fmt.Errorf("find export: %w", err)
	}
	data, err := s.artifacts.Get(ctx, tenantID, objectID(e.ID))
	if err != nil {
		return nil, nil, fmt.Errorf("load export: %w", err)
	}
	return e, data, nil
}

// removeExpired deletes a record's expired exports: the file, then the row
func (s *Service) removeExpired(ctx context.Context, tenantID string) error {
	var ids []string
	err := s.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id::text FROM record_export WHERE tenant_id = $1 AND expires_at <= $2`, tenantID, s.now())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return rows.Err()
	})
	if err != nil {
		return fmt.Errorf("list expired exports: %w", err)
	}
	for _, id := range ids {
		if err := s.artifacts.Delete(ctx, tenantID, objectID(id)); err != nil {
			return fmt.Errorf("delete expired export: %w", err)
		}
		if err := s.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
			_, err := tx.Exec(ctx, `DELETE FROM record_export WHERE tenant_id = $1 AND id = $2`, tenantID, id)
			return err
		}); err != nil {
			return fmt.Errorf("delete expired export: %w", err)
		}
	}
	return nil
}

func objectID(exportID string) string { return "exports/" + exportID }

// ValidationError is a request that can never succeed as written
type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

// row is one table row as JSON, numbers kept as written
type row map[string]interface{}

// Archive builds the record's archive in memory
func (s *Service) Archive(ctx context.Context, tenantID, patientID string) ([]byte, error) {
	var schema int
	if err := s.db.QueryRow(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&schema); err != nil {
		return nil, fmt.Errorf("schema version: %w", err)
	}
	var kind string
	data := map[string][]row{}
	err := s.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		if _, err := tx.Exec(ctx, `SET LOCAL TimeZone = 'UTC'`); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT org_type FROM tenants WHERE id = $1`, tenantID).Scan(&kind); err != nil {
			return fmt.Errorf("record kind: %w", err)
		}
		if kind != "individual" {
			return ErrNotPersonal
		}
		for _, t := range tables {
			rows, err := readRows(ctx, tx, t.query, tenantID)
			if err != nil {
				return fmt.Errorf("read %s: %w", t.name, err)
			}
			data[t.name] = rows
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Ciphertext is opened after the read transaction, as fact reads do
	files := map[string][]byte{}
	for _, d := range data["source_document"] {
		uri, _ := d["storage_uri"].(string)
		if strings.HasPrefix(uri, "inline:") {
			continue
		}
		id := d["id"].(string)
		content, err := s.artifacts.Get(ctx, tenantID, id)
		if err != nil {
			return nil, fmt.Errorf("load document %s: %w", id, err)
		}
		files[documentsDir+id] = content
		d["file"] = documentsDir + id
		delete(d, "storage_uri")
	}
	for _, d := range data["patient"] {
		if err := s.openName(ctx, tenantID, d); err != nil {
			return nil, err
		}
	}
	for _, d := range data["patient_identifier"] {
		if err := s.openIdentifier(ctx, tenantID, d); err != nil {
			return nil, err
		}
	}
	for _, d := range data["extraction_log"] {
		if err := s.openExtraction(ctx, tenantID, d); err != nil {
			return nil, err
		}
	}
	for _, d := range data["patient_fact"] {
		if err := s.openFact(ctx, tenantID, d); err != nil {
			return nil, err
		}
	}
	for _, d := range data["fact_link"] {
		if err := s.openLink(ctx, tenantID, d); err != nil {
			return nil, err
		}
	}
	if err := s.namePrincipals(ctx, data["access_grant"]); err != nil {
		return nil, err
	}

	m := Manifest{Format: Format, FormatVersion: FormatVersion, SchemaVersion: schema, OntologyVersion: s.ontologyVersion,
		ExportedAt: s.now().UTC().Truncate(time.Second), Record: ManifestRecord{Kind: kind, PatientID: patientID},
		Tables: map[string]string{}, Files: map[string]File{}}
	for _, t := range tables {
		var buf bytes.Buffer
		for _, d := range data[t.name] {
			delete(d, "tenant_id")
			for _, c := range t.drop {
				delete(d, c)
			}
			line, err := json.Marshal(d)
			if err != nil {
				return nil, fmt.Errorf("encode %s: %w", t.name, err)
			}
			buf.Write(line)
			buf.WriteByte('\n')
		}
		files[t.file] = buf.Bytes()
		m.Tables[t.file] = t.name
	}
	summary, err := renderSummary(data["patient_fact"], m.ExportedAt)
	if err != nil {
		return nil, err
	}
	files[summaryFile] = summary
	return writeZip(files, m)
}

func readRows(ctx context.Context, tx db.Tx, query, tenantID string) ([]row, error) {
	rs, err := tx.Query(ctx, query, tenantID)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var out []row
	for rs.Next() {
		var raw []byte
		if err := rs.Scan(&raw); err != nil {
			return nil, err
		}
		r, err := decodeRow(raw)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rs.Err()
}

func decodeRow(raw []byte) (row, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var r row
	if err := dec.Decode(&r); err != nil {
		return nil, fmt.Errorf("decode row: %w", err)
	}
	return r, nil
}

// bytea decodes a BYTEA column as to_jsonb writes it ("\x0a1b...")
func bytea(v interface{}) ([]byte, error) {
	s, ok := v.(string)
	if !ok {
		return nil, nil
	}
	return hex.DecodeString(strings.TrimPrefix(s, `\x`))
}

func (s *Service) openIdentifier(ctx context.Context, tenantID string, d row) error {
	enc, err := bytea(d["value_enc"])
	if err != nil || enc == nil {
		return err
	}
	hash, _ := d["value_hash"].(string)
	kind, _ := d["kind"].(string)
	value, err := s.keys.Open(ctx, tenantID, vault.PurposeIdentifier, clinical.IdentifierRecord(kind, hash), enc)
	if err != nil {
		return fmt.Errorf("open identifier %v: %w", d["id"], err)
	}
	d["value"] = string(value)
	return nil
}

// openName opens the record's name, used by the wrong-person check
func (s *Service) openName(ctx context.Context, tenantID string, d row) error {
	enc, err := bytea(d["name_enc"])
	if err != nil || enc == nil {
		return err
	}
	name, err := s.keys.Open(ctx, tenantID, vault.PurposeIdentifier, inbox.NameRecord(fmt.Sprint(d["id"])), enc)
	if err != nil {
		return fmt.Errorf("open name: %w", err)
	}
	d["name"] = string(name)
	return nil
}

func (s *Service) openExtraction(ctx context.Context, tenantID string, d row) error {
	enc, err := bytea(d["payload_enc"])
	if err != nil || enc == nil {
		return err
	}
	started, err := time.Parse(time.RFC3339Nano, fmt.Sprint(d["started_at"]))
	if err != nil {
		return fmt.Errorf("extraction %v started_at: %w", d["log_id"], err)
	}
	plain, err := s.keys.Open(ctx, tenantID, vault.PurposeExtraction, ingest.PayloadRecord(fmt.Sprint(d["source_id"]), started), enc)
	if err != nil {
		return fmt.Errorf("open extraction %v: %w", d["log_id"], err)
	}
	var payload struct {
		RawOutput string `json:"raw_output"`
		Summary   string `json:"summary"`
	}
	if err := json.Unmarshal(plain, &payload); err != nil {
		return fmt.Errorf("decode extraction %v: %w", d["log_id"], err)
	}
	// The model's output as it answered, and its notes, in the clear columns
	d["raw_output_text"], d["summary"] = nilIfEmpty(payload.RawOutput), nilIfEmpty(payload.Summary)
	return nil
}

func (s *Service) openFact(ctx context.Context, tenantID string, d row) error {
	id := fmt.Sprint(d["fact_id"])
	rawEnc, err := bytea(d["raw_name_enc"])
	if err != nil {
		return err
	}
	dataEnc, err := bytea(d["data_enc"])
	if err != nil {
		return err
	}
	raw, err := s.keys.Open(ctx, tenantID, vault.PurposeFact, id+":raw_name", rawEnc)
	if err != nil {
		return fmt.Errorf("open fact %s: %w", id, err)
	}
	data, err := s.keys.Open(ctx, tenantID, vault.PurposeFact, id+":data", dataEnc)
	if err != nil {
		return fmt.Errorf("open fact %s: %w", id, err)
	}
	details, err := decodeRow(data)
	if err != nil {
		return fmt.Errorf("fact %s data: %w", id, err)
	}
	d["raw_name"], d["data"] = string(raw), details
	return nil
}

// openLink puts a link's rationale, as worded, in the clear column of the
// archive (a link not yet backfilled already has it there)
func (s *Service) openLink(ctx context.Context, tenantID string, d row) error {
	if d["rationale_enc"] == nil {
		return nil
	}
	id := fmt.Sprint(d["link_id"])
	enc, err := bytea(d["rationale_enc"])
	if err != nil {
		return err
	}
	plain, err := s.keys.Open(ctx, tenantID, vault.PurposeFact, clinical.RationaleRecord(id), enc)
	if err != nil {
		return fmt.Errorf("open link %s: %w", id, err)
	}
	d["rationale"] = nilIfEmpty(string(plain))
	return nil
}

// namePrincipals adds who each grant was for, as the sign-in provider names
// them (issuer and subject). principal has no row-level security, so the
// application role cannot read it; this looks up only the grants' principals.
func (s *Service) namePrincipals(ctx context.Context, grants []row) error {
	for _, g := range grants {
		var kind string
		var issuer, subject sql.NullString
		err := s.db.QueryRow(ctx, `SELECT kind, issuer, subject FROM principal WHERE id::text = $1`, fmt.Sprint(g["principal_id"])).
			Scan(&kind, &issuer, &subject)
		if err != nil {
			return fmt.Errorf("grant %v principal: %w", g["id"], err)
		}
		g["principal"] = map[string]interface{}{"kind": kind, "issuer": nullable(issuer), "subject": nullable(subject)}
	}
	return nil
}

func nullable(s sql.NullString) interface{} {
	if !s.Valid {
		return nil
	}
	return s.String
}

func nilIfEmpty(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}

// writeZip writes the files and a manifest with each file's SHA-256
func writeZip(files map[string][]byte, m Manifest) ([]byte, error) {
	names := make([]string, 0, len(files))
	for name, content := range files {
		sum := sha256.Sum256(content)
		m.Files[name] = File{Bytes: int64(len(content)), SHA256: hex.EncodeToString(sum[:])}
		names = append(names, name)
	}
	sort.Strings(names)
	manifest, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name string, content []byte) error {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: "noemr-export/" + name, Method: zip.Deflate, Modified: m.ExportedAt})
		if err != nil {
			return err
		}
		_, err = w.Write(content)
		return err
	}
	if err := add(manifestFile, append(manifest, '\n')); err != nil {
		return nil, err
	}
	for _, name := range names {
		if err := add(name, files[name]); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Contents is an archive read back and checked against its manifest
type Contents struct {
	Manifest Manifest
	// Rows by table name, in file order
	Rows map[string][]map[string]interface{}
	// Documents by file name (documents/<id>)
	Documents map[string][]byte
}

// maxArchiveFiles bounds what Read accepts, against archives built to exhaust memory
const maxArchiveFiles = 100_000

// Read opens an archive and checks every file against the manifest. Files the
// manifest does not list, and listed files that are missing, are errors.
func Read(archive []byte, maxBytes int64) (*Contents, error) {
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, &ValidationError{"not a NoEMR export archive"}
	}
	if len(zr.File) > maxArchiveFiles {
		return nil, &ValidationError{"archive has too many files"}
	}
	files := map[string][]byte{}
	var total int64
	for _, f := range zr.File {
		name, ok := strings.CutPrefix(f.Name, "noemr-export/")
		if !ok || name == "" || strings.Contains(name, "..") {
			return nil, &ValidationError{"archive has a file outside noemr-export/"}
		}
		if strings.HasSuffix(name, "/") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, &ValidationError{"archive is damaged"}
		}
		content, err := io.ReadAll(io.LimitReader(rc, maxBytes-total+1))
		rc.Close()
		if err != nil {
			return nil, &ValidationError{"archive is damaged"}
		}
		total += int64(len(content))
		if total > maxBytes {
			return nil, &ValidationError{"archive is larger than this host accepts"}
		}
		files[name] = content
	}
	raw, ok := files[manifestFile]
	if !ok {
		return nil, &ValidationError{"archive has no manifest.json"}
	}
	delete(files, manifestFile)
	c := &Contents{Rows: map[string][]map[string]interface{}{}, Documents: map[string][]byte{}}
	if err := json.Unmarshal(raw, &c.Manifest); err != nil {
		return nil, &ValidationError{"manifest.json is not valid"}
	}
	if c.Manifest.Format != Format || c.Manifest.FormatVersion != FormatVersion {
		return nil, &ValidationError{fmt.Sprintf("archive format %s %d is not supported", c.Manifest.Format, c.Manifest.FormatVersion)}
	}
	if len(files) != len(c.Manifest.Files) {
		return nil, &ValidationError{"archive files do not match its manifest"}
	}
	for name, content := range files {
		want, ok := c.Manifest.Files[name]
		sum := sha256.Sum256(content)
		if !ok || want.SHA256 != hex.EncodeToString(sum[:]) || want.Bytes != int64(len(content)) {
			return nil, &ValidationError{"archive files do not match its manifest"}
		}
		if strings.HasPrefix(name, documentsDir) {
			c.Documents[name] = content
		}
	}
	for file, tableName := range c.Manifest.Tables {
		known := false
		for _, t := range tables {
			known = known || (t.file == file && t.name == tableName)
		}
		if !known {
			return nil, &ValidationError{"archive lists an unknown table: " + tableName}
		}
		content, ok := files[file]
		if !ok {
			return nil, &ValidationError{"archive is missing " + file}
		}
		for _, line := range bytes.Split(bytes.TrimSpace(content), []byte("\n")) {
			if len(line) == 0 {
				continue
			}
			r, err := decodeRow(line)
			if err != nil {
				return nil, &ValidationError{file + " is not valid JSON Lines"}
			}
			c.Rows[tableName] = append(c.Rows[tableName], r)
		}
	}
	return c, nil
}
