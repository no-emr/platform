//go:build integration

package integration

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/no-emr/platform/internal/backfill"
	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/internal/tenant"
	"github.com/no-emr/platform/pkg/models"
	"github.com/no-emr/platform/pkg/storage"
	"github.com/no-emr/platform/pkg/vault"
)

// TestTenantEncryption checks the identity vault against PostgreSQL: nothing
// identifying is stored readable, everything decrypts for its own tenant only,
// rotation and KEK changes keep data readable, and losing the KEK shreds it.
func TestTenantEncryption(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	tenants := tenant.NewStore(e.db)
	svc := tenant.NewService(tenants).WithKeys(e.vault)

	onboarded, err := svc.Onboard(ctx, &models.Tenant{Name: "Encrypted Clinic", OrgType: models.OrgClinic}, "default", []string{"ingest"})
	if err != nil {
		t.Fatal(err)
	}
	tenantID := onboarded.Tenant.ID

	// Patient identifiers: blind index + ciphertext, no plaintext; stable lookups; unlinkable across tenants
	patients := clinical.NewPatientResolver(e.db).WithSealer(e.vault)
	patientID, created, err := patients.ResolveByIdentifier(ctx, tenantID, "phone", "15550104242")
	if err != nil || !created {
		t.Fatalf("resolve = %s %v %v", patientID, created, err)
	}
	again, created, _ := patients.ResolveByIdentifier(ctx, tenantID, "phone", "+1 555 010 4242")
	if again != patientID || created {
		t.Errorf("second lookup = %s created=%v", again, created)
	}
	var plain *string
	var hashA string
	var enc []byte
	e.db.QueryRow(ctx, `SELECT value, value_hash, value_enc FROM patient_identifier WHERE patient_id = $1`, patientID).Scan(&plain, &hashA, &enc)
	if plain != nil || hashA == "" || bytes.Contains(enc, []byte("5550104242")) {
		t.Errorf("identifier stored readable: %v %s", plain, hashA)
	}
	otherTenant := createTenant(t, e)
	otherPatient, _, _ := patients.ResolveByIdentifier(ctx, otherTenant, "phone", "15550104242")
	var hashB string
	e.db.QueryRow(ctx, `SELECT value_hash FROM patient_identifier WHERE patient_id = $1`, otherPatient).Scan(&hashB)
	if hashB == "" || hashB == hashA {
		t.Errorf("blind indexes link tenants: %s vs %s", hashA, hashB)
	}

	// Ciphertext moved to another tenant (or another record) does not decrypt
	sealed, err := e.vault.Seal(ctx, tenantID, vault.PurposeIdentifier, "record-1", []byte("15550104242"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.vault.Open(ctx, otherTenant, vault.PurposeIdentifier, "record-1", sealed); err == nil {
		t.Error("another tenant decrypted the identifier")
	}
	if _, err := e.vault.Open(ctx, tenantID, vault.PurposeIdentifier, "record-2", sealed); err == nil {
		t.Error("ciphertext decrypted under another record ID")
	}

	// Structured writes: the payload and label live in the encrypted extraction payload
	writer := ingest.NewWriteService(e.db, e.facts, e.ontology).WithSealer(e.vault)
	result, err := writer.RecordFacts(ctx, tenantID, patientID, ingest.Actor{ID: "key:test", Origin: ingest.OriginAPI}, ingest.DocAPIEntry,
		"from Dr. visit note", "", []clinical.Fact{{FactType: "FACT_SYMPTOM", RawName: "dizziness", Assertion: "present",
			Tags: []string{"FACT_SYMPTOM"}, Confidence: 0.9}})
	if err != nil {
		t.Fatal(err)
	}
	var rawOutput, summary *string
	var payload, metadata []byte
	var startedAt time.Time
	e.db.QueryRow(ctx, `SELECT raw_output::text, summary, payload_enc, started_at FROM extraction_log WHERE source_id = $1`, result.SourceID).
		Scan(&rawOutput, &summary, &payload, &startedAt)
	e.db.QueryRow(ctx, `SELECT metadata FROM source_document WHERE id = $1`, result.SourceID).Scan(&metadata)
	if rawOutput != nil || summary != nil || !vault.IsSealed(payload) || bytes.Contains(metadata, []byte("visit note")) {
		t.Errorf("extraction payload stored readable (metadata %s)", metadata)
	}
	opened, err := e.vault.Open(ctx, tenantID, vault.PurposeExtraction, ingest.PayloadRecord(result.SourceID, startedAt), payload)
	if err != nil || !bytes.Contains(opened, []byte("dizziness")) || !bytes.Contains(opened, []byte("visit note")) {
		t.Errorf("payload does not decrypt from the stored row: %v", err)
	}

	// Artifacts: ciphertext on disk under the tenant prefix
	dir := t.TempDir()
	fs, _ := storage.NewFileStore(dir)
	artifacts := vault.NewArtifactStore(fs, e.vault)
	sourceID := uuid.New().String()
	if _, err := artifacts.Put(ctx, tenantID, sourceID, []byte("%PDF lab report: creatinine 2.1"), "application/pdf"); err != nil {
		t.Fatal(err)
	}
	onDisk, _ := os.ReadFile(filepath.Join(dir, "tenants", tenantID, sourceID))
	if len(onDisk) == 0 || bytes.Contains(onDisk, []byte("creatinine")) {
		t.Error("artifact stored readable")
	}
	if got, err := artifacts.Get(ctx, tenantID, sourceID); err != nil || !bytes.Contains(got, []byte("creatinine")) {
		t.Errorf("artifact get = %v", err)
	}
	if _, err := artifacts.Get(ctx, otherTenant, sourceID); err == nil {
		t.Error("another tenant read the artifact")
	}

	// Rotation: new ciphertext uses the new key version; old ciphertext still decrypts
	version, err := svc.RotateKey(ctx, tenantID)
	if err != nil || version != 2 {
		t.Fatalf("rotate = %d, %v", version, err)
	}
	fresh, _ := e.vault.Seal(ctx, tenantID, vault.PurposeIdentifier, "r", []byte("x"))
	if fresh[6] != 2 {
		t.Errorf("new ciphertext key version = %d", fresh[6])
	}
	if plain, err := e.vault.Open(ctx, tenantID, vault.PurposeIdentifier, "record-1", sealed); err != nil || string(plain) != "15550104242" {
		t.Errorf("old ciphertext after rotation: %v", err)
	}

	// Changing the tenant's KEK re-wraps its keys; data stays readable
	if err := e.vault.SetTenantKEK(ctx, tenantID, "local://clinic-own-key"); err != nil {
		t.Fatal(err)
	}
	var kekURIs []string
	rows, _ := e.db.Query(ctx, `SELECT DISTINCT kek_uri FROM tenant_key WHERE tenant_id = $1`, tenantID)
	for rows.Next() {
		var k string
		rows.Scan(&k)
		kekURIs = append(kekURIs, k)
	}
	rows.Close()
	if len(kekURIs) != 1 || kekURIs[0] != "local://clinic-own-key" {
		t.Errorf("tenant keys wrapped by %v", kekURIs)
	}
	if plain, err := e.vault.Open(ctx, tenantID, vault.PurposeIdentifier, "record-1", sealed); err != nil || string(plain) != "15550104242" {
		t.Errorf("ciphertext after KEK change: %v", err)
	}

	// Crypto-shredding: without the tenant's keys nothing decrypts, and nothing is silently re-created
	shredded := createTenant(t, e)
	shreddedPatient, _, err := patients.ResolveByIdentifier(ctx, shredded, "mrn", "SHRED-1")
	if err != nil {
		t.Fatal(err)
	}
	var shreddedEnc []byte
	var shreddedHash string
	e.db.QueryRow(ctx, `SELECT value_enc, value_hash FROM patient_identifier WHERE patient_id = $1`, shreddedPatient).Scan(&shreddedEnc, &shreddedHash)
	e.db.Exec(ctx, `DELETE FROM tenant_key WHERE tenant_id = $1 AND purpose = 'data'`, shredded)
	e.vault.Forget(shredded)
	if _, err := e.vault.Open(ctx, shredded, vault.PurposeIdentifier, clinical.IdentifierRecord("mrn", shreddedHash), shreddedEnc); !errors.Is(err, vault.ErrKeyUnavailable) {
		t.Errorf("shredded data error = %v", err)
	}
}

// TestEncryptionBackfill converts rows stored in plaintext
func TestEncryptionBackfill(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	tenantID := createTenant(t, e)

	// Legacy plaintext, as written before encryption
	plainPatients := clinical.NewPatientResolver(e.db) // no sealer: legacy plaintext identifiers
	patientID, _, err := plainPatients.ResolveByIdentifier(ctx, tenantID, "phone", "15550107777")
	if err != nil {
		t.Fatal(err)
	}
	sourceID := uuid.New().String()
	dir := t.TempDir()
	fs, _ := storage.NewFileStore(dir)
	uri, _ := fs.Put(ctx, sourceID, []byte("legacy lab slip bytes"), "image/jpeg")
	src := ingest.NewSource(sourceID, tenantID, "chat", "media-"+sourceID, "image/jpeg", uri, []byte("legacy lab slip bytes"))
	if _, err := e.sources.CreateSource(ctx, src); err != nil {
		t.Fatal(err)
	}
	if err := e.sources.RecordFailure(ctx, ingest.ExtractionLog{TenantID: tenantID, SourceID: sourceID, StartedAt: time.Now(),
		RawOutput: []byte(`{"facts":[{"raw_name":"metformin"}]}`), Summary: "model notes"}); err != nil {
		t.Fatal(err)
	}

	// The shared test database holds other tests' tenants (with other test KEKs): scope to this one
	report, err := backfill.RunTenants(ctx, e.db, e.vault, fs, []string{tenantID})
	if err != nil {
		t.Fatalf("backfill: %v (%+v)", err, report)
	}
	// Running again converts nothing new
	if second, err := backfill.RunTenants(ctx, e.db, e.vault, fs, []string{tenantID}); err != nil || second.Identifiers != 0 || second.Payloads != 0 || second.Artifacts != 0 {
		t.Errorf("second run = %+v, %v", second, err)
	}

	counts := map[string]string{
		"identifiers": `SELECT COUNT(*) FROM patient_identifier WHERE tenant_id = $1 AND value IS NOT NULL`,
		"payloads":    `SELECT COUNT(*) FROM extraction_log WHERE tenant_id = $1 AND (raw_output IS NOT NULL OR summary IS NOT NULL)`,
		"artifacts":   `SELECT COUNT(*) FROM source_document WHERE tenant_id = $1 AND storage_uri NOT LIKE '%tenants/%'`,
	}
	for name, q := range counts {
		var n int
		if err := e.db.QueryRow(ctx, q, tenantID).Scan(&n); err != nil || n != 0 {
			t.Errorf("plaintext %s remaining = %d (%v)", name, n, err)
		}
	}

	// Everything still works through the encrypted path
	same, created, _ := clinical.NewPatientResolver(e.db).WithSealer(e.vault).ResolveByIdentifier(ctx, tenantID, "phone", "15550107777")
	if same != patientID || created {
		t.Errorf("patient after backfill = %s created=%v", same, created)
	}
	if _, err := fs.Get(ctx, sourceID); !errors.Is(err, storage.ErrNotFound) {
		t.Error("plaintext artifact not deleted")
	}
	if got, err := vault.NewArtifactStore(fs, e.vault).Get(ctx, tenantID, sourceID); err != nil || string(got) != "legacy lab slip bytes" {
		t.Errorf("artifact after backfill = %q, %v", got, err)
	}
	var started time.Time
	var payload []byte
	e.db.QueryRow(ctx, `SELECT started_at, payload_enc FROM extraction_log WHERE source_id = $1`, sourceID).Scan(&started, &payload)
	if plain, err := e.vault.Open(ctx, tenantID, vault.PurposeExtraction, ingest.PayloadRecord(sourceID, started), payload); err != nil ||
		!bytes.Contains(plain, []byte("metformin")) {
		t.Errorf("payload after backfill: %v", err)
	}
}
