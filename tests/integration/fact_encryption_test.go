//go:build integration

package integration

import (
	"bytes"
	"context"
	"crypto/rand"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/no-emr/platform/internal/backfill"
	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/pkg/config"
	"github.com/no-emr/platform/pkg/db"
	"github.com/no-emr/platform/pkg/vault"
)

func medication(raw, inn, start string) []clinical.Fact {
	return []clinical.Fact{{FactType: "FACT_MEDICATION", RawName: raw, Assertion: "present", Status: "active",
		Data: map[string]interface{}{"drug_name_raw": raw, "drug_name_inn": inn, "dose_value": 500.0, "dose_unit": "mg", "start_date": start},
		Tags: []string{"FACT_MEDICATION"}, Confidence: 0.9}}
}

func TestFactsAreSealed(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	tenantID := createTenant(t, e)
	patientID, _, _ := e.patients.ResolveByIdentifier(ctx, tenantID, "phone", "15550100077")
	writer := ingest.NewWriteService(e.db, e.facts, e.ontology)
	actor := ingest.Actor{ID: "key:test", Origin: ingest.OriginAPI}
	first, err := writer.RecordFacts(ctx, tenantID, patientID, actor, ingest.DocAPIEntry, "", "", medication("Glycomet 500", "Metformin", "2026-01-01"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := writer.RecordFacts(ctx, tenantID, patientID, actor, ingest.DocAPIEntry, "", "", medication("Metformin 500", "metformin", "2026-02-01"))
	if err != nil {
		t.Fatal(err)
	}

	// No clear wording or details are stored anywhere in patient_fact
	var clearColumns int
	e.db.QueryRow(ctx, `SELECT COUNT(*) FROM information_schema.columns
		WHERE table_name = 'patient_fact' AND column_name IN ('raw_name', 'data')`).Scan(&clearColumns)
	if clearColumns != 0 {
		t.Errorf("patient_fact still has %d clear columns", clearColumns)
	}
	var rawEnc, dataEnc []byte
	var group string
	if err := e.db.QueryRow(ctx, `SELECT raw_name_enc, data_enc, group_key FROM patient_fact WHERE fact_id = $1`, second.FactIDs[0]).
		Scan(&rawEnc, &dataEnc, &group); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(rawEnc, []byte("Metformin")) || bytes.Contains(dataEnc, []byte("metformin")) || strings.Contains(group, "metformin") {
		t.Fatal("fact wording is readable in the row")
	}

	// Ciphertext is bound to its record, fact and field
	if got, err := e.vault.Open(ctx, tenantID, vault.PurposeFact, second.FactIDs[0]+":raw_name", rawEnc); err != nil || string(got) != "Metformin 500" {
		t.Errorf("open raw_name = %q %v", got, err)
	}
	for name, open := range map[string]func() error{
		"another fact": func() error {
			_, err := e.vault.Open(ctx, tenantID, vault.PurposeFact, first.FactIDs[0]+":raw_name", rawEnc)
			return err
		},
		"another field": func() error {
			_, err := e.vault.Open(ctx, tenantID, vault.PurposeFact, second.FactIDs[0]+":data", rawEnc)
			return err
		},
		"another record": func() error {
			_, err := e.vault.Open(ctx, createTenant(t, e), vault.PurposeFact, second.FactIDs[0]+":raw_name", rawEnc)
			return err
		},
	} {
		if open() == nil {
			t.Errorf("raw_name opened under %s", name)
		}
	}

	// Reads open the ciphertext; the views group the two spellings as one drug
	got, err := e.facts.FactsByID(ctx, tenantID, patientID, []string{first.FactIDs[0], second.FactIDs[0]})
	if err != nil || len(got) != 2 || got[0].RawName != "Glycomet 500" || got[1].Data["drug_name_inn"] != "metformin" || got[1].Data["dose_value"] != 500.0 {
		t.Fatalf("read = %+v %v", got, err)
	}
	meds, err := e.facts.CurrentMedications(ctx, tenantID, patientID)
	if err != nil || len(meds) != 1 || meds[0].FactID != second.FactIDs[0] {
		t.Errorf("current medications = %d %v", len(meds), err)
	}
	// A store without keys refuses, rather than returning facts without wording
	if _, err := clinical.NewPostgresFactStore(e.db, nil).FactsByID(ctx, tenantID, patientID, first.FactIDs); err == nil {
		t.Error("a store without keys read facts")
	}
	if _, err := ingest.NewWriteService(e.db, clinical.NewPostgresFactStore(e.db, nil), e.ontology).
		RecordFacts(ctx, tenantID, patientID, actor, ingest.DocAPIEntry, "", "", medication("X", "x", "2026-03-01")); err == nil {
		t.Error("a store without keys wrote facts")
	}
	// Strictly append-only again
	if _, err := e.db.Exec(ctx, `UPDATE patient_fact SET group_key = NULL WHERE fact_id = $1`, first.FactIDs[0]); err == nil {
		t.Error("a fact was updated")
	}
}

// TestFactEncryptionUpgrade migrates a scratch database to 011, stores facts in
// clear as the code before encryption did, and checks that 012 waits for the
// backfill and then leaves every fact readable
func TestFactEncryptionUpgrade(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	scratch, migrations := scratchDB(t, e)
	var upTo011 []*db.Migration
	for _, m := range migrations {
		if m.Version <= 11 {
			upTo011 = append(upTo011, m)
		}
	}
	migrator := db.NewMigrator(scratch)
	if err := migrator.MigrateUp(ctx, upTo011); err != nil {
		t.Fatalf("migrate to 011: %v", err)
	}
	if err := clinical.SeedOntology(ctx, scratch, e.ontology); err != nil {
		t.Fatal(err)
	}

	// Facts as written before encryption
	tenantID, patientID, sourceID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	seed := []struct {
		q    string
		args []interface{}
	}{
		{`INSERT INTO tenants (id, name) VALUES ($1, 'Upgrade Record')`, []interface{}{tenantID}},
		{`INSERT INTO patient (id, tenant_id) VALUES ($2, $1)`, []interface{}{tenantID, patientID}},
		{`INSERT INTO source_document (id, tenant_id, patient_id, channel_type, channel_message_id, mime_type, size_bytes, storage_uri, sha256)
		  VALUES ($3, $1, $2, 'api', 'm1', 'application/json', 2, 'inline:extraction_log', 'x')`, []interface{}{tenantID, patientID, sourceID}},
		{`INSERT INTO patient_fact (tenant_id, patient_id, source_id, ts, fact_type, raw_name, data, tags, confidence, assertion, clinical_status, ts_source)
		  VALUES ($1, $2, $3, '2026-01-01', 'FACT_MEDICATION', 'Glycomet 500', '{"drug_name_inn": "Metformin", "end_date": "2099-01-01"}',
		          '{FACT_MEDICATION}', 0.9, 'present', 'active', 'stated'),
		         ($1, $2, $3, '2026-02-01', 'FACT_MEDICATION', 'metformin 1g', '{"drug_name_inn": "metformin"}',
		          '{FACT_MEDICATION}', 0.9, 'present', 'active', 'stated'),
		         ($1, $2, $3, '2026-02-01', 'FACT_ALLERGY', 'Penicillin', '{"allergen": "Penicillin", "reaction": "rash"}',
		          '{FACT_ALLERGY}', 0.9, 'present', 'active', 'stated')`, []interface{}{tenantID, patientID, sourceID}},
	}
	for _, x := range seed {
		if _, err := scratch.Exec(ctx, x.q, x.args...); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}

	// 012 refuses while any fact is in clear, and changes nothing
	err := migrator.MigrateUp(ctx, migrations)
	if err == nil || !strings.Contains(err.Error(), "encrypt-backfill") {
		t.Fatalf("012 before the backfill = %v", err)
	}

	kek := make([]byte, 32)
	rand.Read(kek)
	wrapper, _ := vault.NewLocalWrapper(kek)
	keys, err := vault.New(scratch, wrapper, "local://test", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	report, err := backfill.Run(ctx, scratch, keys, nil)
	if err != nil || report.Facts != 3 {
		t.Fatalf("backfill = %+v %v", report, err)
	}
	if err := migrator.MigrateUp(ctx, migrations); err != nil {
		t.Fatalf("012 after the backfill: %v", err)
	}
	if again, err := backfill.Run(ctx, scratch, keys, nil); err != nil || again.Facts != 0 {
		t.Errorf("backfill after 012 = %+v %v", again, err)
	}

	facts := clinical.NewPostgresFactStore(scratch, keys)
	meds, err := facts.CurrentMedications(ctx, tenantID, patientID)
	if err != nil || len(meds) != 1 || meds[0].RawName != "metformin 1g" {
		t.Fatalf("current medications after upgrade = %+v %v", meds, err)
	}
	allergies, err := facts.Allergies(ctx, tenantID, patientID)
	if err != nil || len(allergies) != 1 || allergies[0].Data["reaction"] != "rash" {
		t.Errorf("allergies after upgrade = %+v %v", allergies, err)
	}
}

// scratchDB creates an empty database beside the test one, dropped after the
// test: a second host. It returns the repository's migrations, not applied.
func scratchDB(t *testing.T, e *env) (*db.PostgresDB, []*db.Migration) {
	t.Helper()
	name := "noemr_scratch_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := e.db.Exec(context.Background(), "CREATE DATABASE "+name); err != nil {
		t.Skipf("cannot create a scratch database: %v", err)
	}
	dsn, _ := url.Parse(os.Getenv("NOEMR_TEST_DATABASE_URL"))
	dsn.Path = "/" + name
	scratch, err := db.NewPostgres(config.DatabaseConfig{DSN: dsn.String(), MaxOpenConns: 3, MaxIdleConns: 1,
		ConnMaxLifetime: time.Minute, AppRole: "noemr_app"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		scratch.Close()
		e.db.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	})
	migrations, err := db.LoadMigrationsFromDir(os.DirFS("../../migrations"), ".")
	if err != nil {
		t.Fatal(err)
	}
	return scratch, migrations
}
