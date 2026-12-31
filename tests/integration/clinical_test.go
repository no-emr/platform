//go:build integration

// Integration tests for the clinical data platform against a real PostgreSQL.
//
//	docker compose up -d postgres
//	NOEMR_TEST_DATABASE_URL=postgresql://platform:dev_password@localhost:5432/platform?sslmode=disable \
//	  go test -tags=integration ./tests/integration/...
//
// The test applies migrations and seeds the ontology itself. It creates its own
// tenants and never deletes data from other tenants.
package integration

import (
	"context"
	"database/sql"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"crypto/rand"

	"github.com/google/uuid"

	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/internal/mcp"
	"github.com/no-emr/platform/pkg/config"
	"github.com/no-emr/platform/pkg/db"
	"github.com/no-emr/platform/pkg/logger"
	"github.com/no-emr/platform/pkg/vault"
)

type env struct {
	db       *db.PostgresDB
	ontology *clinical.Ontology
	facts    *clinical.PostgresFactStore
	patients *clinical.PatientResolver
	sources  *ingest.Store
	tools    *mcp.Tools
	// vault uses a local KEK; tests that exercise encryption wire it explicitly
	vault *vault.Vault
}

func setup(t *testing.T) *env {
	t.Helper()
	dsn := os.Getenv("NOEMR_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("NOEMR_TEST_DATABASE_URL not set")
	}
	logger.Initialize("production")
	ctx := context.Background()

	database, err := db.NewPostgres(config.DatabaseConfig{DSN: dsn, MaxOpenConns: 5, MaxIdleConns: 2,
		ConnMaxLifetime: time.Minute, AppRole: "noemr_app"})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	migrations, err := db.LoadMigrationsFromDir(os.DirFS("../../migrations"), ".")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.NewMigrator(database).MigrateUp(ctx, migrations); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	o, err := clinical.LoadOntology("../../ontology/tags.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := clinical.SeedOntology(ctx, database, o); err != nil {
		t.Fatalf("seed ontology: %v", err)
	}
	// Seeding twice must be idempotent
	if err := clinical.SeedOntology(ctx, database, o); err != nil {
		t.Fatalf("re-seed ontology: %v", err)
	}

	kek := make([]byte, 32)
	if _, err := rand.Read(kek); err != nil {
		t.Fatal(err)
	}
	wrapper, err := vault.NewLocalWrapper(kek)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := vault.New(database, wrapper, "local://test", time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	facts := clinical.NewPostgresFactStore(database, keys)
	patients := clinical.NewPatientResolver(database)
	return &env{
		db: database, ontology: o, facts: facts, patients: patients,
		sources: ingest.NewStore(database), tools: mcp.NewTools(facts, patients, o), vault: keys,
	}
}

// createTenant inserts a tenant row as the owner (tenants has no RLS)
func createTenant(t *testing.T, e *env) string {
	t.Helper()
	id := uuid.New().String()
	_, err := e.db.Exec(context.Background(), `INSERT INTO tenants (id, name, org_type) VALUES ($1, 'Integration Clinic', 'clinic')`, id)
	if err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	return id
}

var jsonBlock = regexp.MustCompile("(?s)```json\\s*\\n(.*?)\\n```")

// prescriptionExamples returns the extraction JSON of Examples 1.1-1.3
func prescriptionExamples(t *testing.T) map[string]string {
	t.Helper()
	data, err := os.ReadFile("../../prompts/extraction/prescription.examples.md")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	sections := strings.Split(string(data), "\n## Example ")
	for _, sec := range sections[1:] {
		name := strings.SplitN(sec, ":", 2)[0]
		if name != "1.1" && name != "1.2" && name != "1.3" {
			continue
		}
		for _, m := range jsonBlock.FindAllStringSubmatch(sec, -1) {
			if strings.Contains(m[1], `"facts"`) {
				out[name] = m[1]
				break
			}
		}
	}
	if len(out) != 3 {
		t.Fatalf("found %d prescription examples, want 3", len(out))
	}
	return out
}

// ingestExtraction stores raw extraction JSON as if the processor had produced it
func ingestExtraction(t *testing.T, e *env, tenantID, patientID, raw string, received time.Time) string {
	t.Helper()
	sourceID, _ := ingestWithRefs(t, e, tenantID, patientID, raw, received, nil)
	return sourceID
}

// ingestWithRefs is ingestExtraction with EXISTING RECORD refs; it returns the outcome too
func ingestWithRefs(t *testing.T, e *env, tenantID, patientID, raw string, received time.Time, refs map[string]clinical.ExistingRef) (string, clinical.Outcome) {
	t.Helper()
	ctx := context.Background()
	sourceID := uuid.New().String()
	src := ingest.NewSource(sourceID, tenantID, "chat", "msg-"+sourceID, "image/jpeg", "file:///test/"+sourceID, []byte(raw))
	src.ReceivedAt = received
	recorded, err := e.sources.CreateSource(ctx, src)
	if err != nil || recorded != sourceID {
		t.Fatalf("create source: %v (id %s)", err, recorded)
	}
	// Redelivery of the same channel message maps to the same source
	src.ID = uuid.New().String()
	if again, err := e.sources.CreateSource(ctx, src); err != nil || again != sourceID {
		t.Fatalf("duplicate source: %v (id %s)", err, again)
	}
	if err := e.sources.StartProcessing(ctx, tenantID, sourceID, patientID, ingest.DocPrescriptionImage); err != nil {
		t.Fatalf("start processing: %v", err)
	}

	ex, err := clinical.ParseExtraction([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	outcome := clinical.Prepare(ex, e.ontology, clinical.PrepareOptions{ReceivedAt: received, PipelineVersion: "test", ExistingRefs: refs})
	if outcome.RejectedLinks != 0 {
		t.Fatalf("rejected links: %v", outcome.Problems)
	}
	log := ingest.ExtractionLog{
		TenantID: tenantID, SourceID: sourceID, PatientID: patientID, StartedAt: time.Now().UTC(), Status: "completed",
		SourceType: ex.SourceType, PromptVersion: "test", OntologyVersion: e.ontology.Version,
		FactsExtracted: len(ex.Facts), FactsStored: len(outcome.Facts), RawOutput: []byte(raw),
	}
	writer := ingest.NewWriter(e.db, e.facts)
	log.LinksExtracted, log.LinksStored = outcome.LinksExtracted, len(outcome.Links)
	if _, err := writer.Commit(ctx, log, outcome); err != nil {
		t.Fatalf("commit extraction: %v", err)
	}
	return sourceID, outcome
}

func TestPrescriptionExamplesEndToEnd(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	tenantID := createTenant(t, e)

	patientID, created, err := e.patients.ResolveByIdentifier(ctx, tenantID, "phone", "+1 (555) 010-0001")
	if err != nil || !created {
		t.Fatalf("resolve patient: %v created=%v", err, created)
	}
	same, created, err := e.patients.ResolveByIdentifier(ctx, tenantID, "phone", "15550100001")
	if err != nil || created || same != patientID {
		t.Fatalf("second resolve = %s created=%v err=%v", same, created, err)
	}

	received := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	var sourceIDs []string
	for _, name := range []string{"1.1", "1.2", "1.3"} {
		sourceIDs = append(sourceIDs, ingestExtraction(t, e, tenantID, patientID, prescriptionExamples(t)[name], received))
	}

	// All medications: metformin, lisinopril, atorvastatin, amoxicillin-clavulanate, oxycodone
	meds, terr := e.tools.GetFacts(ctx, tenantID, mcp.GetFactsInput{PatientID: patientID, FactTypes: []string{"FACT_MEDICATION"}})
	if terr != nil {
		t.Fatalf("get_facts: %v", terr)
	}
	if meds.TotalCount != 5 || len(meds.Facts) != 5 || meds.HasMore {
		t.Fatalf("medications = %d (total %d)", len(meds.Facts), meds.TotalCount)
	}

	// Hierarchy: MEDCLASS_ANTIMICROBIAL matches the penicillin-tagged antibiotic
	abx, terr := e.tools.GetFacts(ctx, tenantID, mcp.GetFactsInput{PatientID: patientID, TagsAny: []string{"MEDCLASS_ANTIMICROBIAL"}})
	if terr != nil || abx.TotalCount != 1 || !strings.Contains(abx.Facts[0].RawName, "Amox") {
		t.Fatalf("antimicrobials = %+v, %v", abx, terr)
	}

	// AND across tags; exclusion
	cardiac, _ := e.tools.GetFacts(ctx, tenantID, mcp.GetFactsInput{PatientID: patientID,
		FactTypes: []string{"FACT_MEDICATION"}, TagsAll: []string{"ORGAN_CARDIAC", "MEDCLASS_ANTIHYPERTENSIVE"}})
	if cardiac.TotalCount != 1 {
		t.Errorf("cardiac antihypertensives = %d, want 1", cardiac.TotalCount)
	}
	nonOpioid, _ := e.tools.GetFacts(ctx, tenantID, mcp.GetFactsInput{PatientID: patientID,
		FactTypes: []string{"FACT_MEDICATION"}, TagsExclude: []string{"MEDCLASS_OPIOID"}})
	if nonOpioid.TotalCount != 4 {
		t.Errorf("non-opioid meds = %d, want 4", nonOpioid.TotalCount)
	}

	// Pagination
	page, _ := e.tools.GetFacts(ctx, tenantID, mcp.GetFactsInput{PatientID: patientID, Limit: 4, OrderBy: "fact_type ASC"})
	if page.TotalCount != 11 || len(page.Facts) != 4 || !page.HasMore {
		t.Errorf("page = %d of %d has_more=%v", len(page.Facts), page.TotalCount, page.HasMore)
	}

	// Unknown tag -> INVALID_TAG with suggestions
	_, terr = e.tools.GetFacts(ctx, tenantID, mcp.GetFactsInput{PatientID: patientID, TagsAny: []string{"MEDCLASS_PENICILIN"}})
	if terr == nil || terr.Code != mcp.CodeInvalidTag || len(terr.Details["suggestions"].([]string)) == 0 {
		t.Errorf("invalid tag error = %+v", terr)
	}

	// Timeline groups everything under its clinical date
	timeline, terr := e.tools.GetTimeline(ctx, tenantID, mcp.GetTimelineInput{PatientID: patientID, GroupBy: "month"})
	if terr != nil || timeline.TotalCount != 11 || len(timeline.Timeline) == 0 {
		t.Errorf("timeline = %+v, %v", timeline, terr)
	}

	// Summary reads the derived views
	summary, terr := e.tools.GetPatientSummary(ctx, tenantID, mcp.GetPatientSummaryInput{PatientID: patientID})
	if terr != nil {
		t.Fatal(terr)
	}
	if n := len(summary.Sections["conditions"]); n != 6 {
		t.Errorf("active conditions = %d, want 6", n)
	}
	if n := len(summary.Sections["medications"]); n < 4 {
		t.Errorf("current medications = %d, want >= 4", n)
	}

	// Correction: a superseding fact replaces the original in default queries
	metformin, _ := e.tools.GetFacts(ctx, tenantID, mcp.GetFactsInput{PatientID: patientID, TagsAny: []string{"MEDCLASS_BIGUANIDE"}})
	if metformin.TotalCount != 1 {
		t.Fatalf("metformin facts = %d", metformin.TotalCount)
	}
	orig := metformin.Facts[0]
	err = e.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		data := map[string]interface{}{"drug_name_raw": "Metformin", "dose_value": 1000.0, "dose_unit": "mg", "frequency": "BID"}
		_, err := e.facts.InsertFacts(ctx, tx, tenantID, patientID, sourceIDs[0], []clinical.NewFact{{
			TS: received.Add(time.Hour), FactType: "FACT_MEDICATION", RawName: "Metformin 1000mg BID (corrected)",
			Data: data, Tags: orig.Tags, Confidence: 1, SupersedesFactID: orig.FactID,
			Assertion: clinical.AssertionPresent, Status: clinical.StatusActive, TSSource: clinical.TSStated,
		}})
		return err
	})
	if err != nil {
		t.Fatalf("insert correction: %v", err)
	}
	after, _ := e.tools.GetFacts(ctx, tenantID, mcp.GetFactsInput{PatientID: patientID, TagsAny: []string{"MEDCLASS_BIGUANIDE"}})
	if after.TotalCount != 1 || !strings.Contains(after.Facts[0].RawName, "corrected") {
		t.Errorf("effective metformin = %+v", after.Facts)
	}
	all, _ := e.tools.GetFacts(ctx, tenantID, mcp.GetFactsInput{PatientID: patientID, TagsAny: []string{"MEDCLASS_BIGUANIDE"}, IncludeSuperseded: true})
	if all.TotalCount != 2 {
		t.Errorf("metformin incl. superseded = %d, want 2", all.TotalCount)
	}

	// The ontology seeds only the tag hierarchy: no interaction or contraindication rules
	var rules int
	if err := e.db.QueryRow(ctx, `SELECT COUNT(*) FROM canonical_tag_relation WHERE relation_type <> 'is_a'`).Scan(&rules); err != nil || rules != 0 {
		t.Errorf("tag relations other than is_a = %d (%v)", rules, err)
	}

	// extraction_log rows exist for every source
	var logs int
	e.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT COUNT(*) FROM extraction_log WHERE tenant_id = $1`, tenantID).Scan(&logs)
	})
	if logs != 3 {
		t.Errorf("extraction logs = %d, want 3", logs)
	}
}

func TestTenantIsolationAndAppendOnly(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	tenantA, tenantB := createTenant(t, e), createTenant(t, e)

	patientA, _, err := e.patients.ResolveByIdentifier(ctx, tenantA, "phone", "15550100002")
	if err != nil {
		t.Fatal(err)
	}
	ingestExtraction(t, e, tenantA, patientA, prescriptionExamples(t)["1.2"], time.Now())

	// Tenant B cannot see tenant A's patient, through the tools or the store
	if _, terr := e.tools.GetFacts(ctx, tenantB, mcp.GetFactsInput{PatientID: patientA}); terr == nil || terr.Code != mcp.CodePatientNotFound {
		t.Errorf("cross-tenant get_facts error = %+v", terr)
	}
	facts, total, err := e.facts.QueryFacts(ctx, clinical.FactQuery{TenantID: tenantB, PatientID: patientA})
	if err != nil || total != 0 || len(facts) != 0 {
		t.Errorf("cross-tenant store query = %d facts, %v", total, err)
	}

	// RLS: tenant B session cannot read tenant A rows even without a tenant filter
	var visible int
	e.db.WithTenant(ctx, tenantB, func(tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT COUNT(*) FROM patient_fact WHERE patient_id = $1`, patientA).Scan(&visible)
	})
	if visible != 0 {
		t.Errorf("RLS leak: tenant B sees %d of tenant A's facts", visible)
	}

	// RLS: inserting a row for another tenant is rejected
	err = e.db.WithTenant(ctx, tenantB, func(tx db.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO patient (tenant_id) VALUES ($1)`, tenantA)
		return err
	})
	if err == nil {
		t.Error("RLS allowed inserting a patient for another tenant")
	}

	// Append-only: the app role has no UPDATE grant, and the owner is stopped by the trigger
	err = e.db.WithTenant(ctx, tenantA, func(tx db.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE patient_fact SET confidence = 0.1 WHERE tenant_id = $1`, tenantA)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("app role update error = %v", err)
	}
	_, err = e.db.Exec(ctx, `UPDATE patient_fact SET confidence = 0.1 WHERE tenant_id = $1`, tenantA)
	if err == nil || !strings.Contains(err.Error(), "append-only") {
		t.Errorf("owner update error = %v", err)
	}
}

// clinicalNoteACNExample returns the linked transcript example (Example 3.ACN)
func clinicalNoteACNExample(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("../../prompts/extraction/clinical_note.examples.md")
	if err != nil {
		t.Fatal(err)
	}
	sec := strings.SplitN(string(data), "## Example 3.ACN", 2)
	if len(sec) != 2 {
		t.Fatal("Example 3.ACN not found")
	}
	for _, m := range jsonBlock.FindAllStringSubmatch(sec[1], -1) {
		if strings.Contains(m[1], `"facts"`) {
			return m[1]
		}
	}
	t.Fatal("no extraction JSON in Example 3.ACN")
	return ""
}

func TestFactGraphLinks(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	tenantID := createTenant(t, e)
	patientID, _, err := e.patients.ResolveByIdentifier(ctx, tenantID, "phone", "15550100009")
	if err != nil {
		t.Fatal(err)
	}

	received := time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC)
	_, outcome := ingestWithRefs(t, e, tenantID, patientID, clinicalNoteACNExample(t), received, nil)
	if len(outcome.Links) != 7 {
		t.Fatalf("prepared links = %d, want 7", len(outcome.Links))
	}

	// Metformin: indicated_for diabetes, caution_due_to eGFR and CKD
	met, terr := e.tools.GetFacts(ctx, tenantID, mcp.GetFactsInput{PatientID: patientID, TagsAny: []string{"MEDCLASS_BIGUANIDE"}, IncludeLinks: true})
	if terr != nil || met.TotalCount != 1 {
		t.Fatalf("metformin = %+v, %v", met, terr)
	}
	metID := met.Facts[0].FactID
	types := map[string]int{}
	for _, l := range met.Links {
		if l.SourceFactID == metID {
			types[l.LinkType]++
		}
	}
	if types["indicated_for"] != 1 || types["caution_due_to"] != 2 {
		t.Errorf("metformin outgoing links = %v", types)
	}

	// Graph walk: metformin -> eGFR -> CKD (via manifested_by) at depth 2
	related, terr := e.tools.GetRelatedFacts(ctx, tenantID, mcp.GetRelatedFactsInput{PatientID: patientID, FactID: metID, Depth: 2})
	if terr != nil {
		t.Fatal(terr)
	}
	names := []string{}
	for _, f := range related.Facts {
		names = append(names, f.RawName)
	}
	joined := strings.Join(names, " | ")
	for _, want := range []string{"Metformin", "eGFR dropped to 35", "chronic kidney disease", "creatinine"} {
		if !strings.Contains(joined, want) {
			t.Errorf("depth-2 graph missing %q: %s", want, joined)
		}
	}
	// The note does not connect amoxicillin to the kidney findings, so no link reaches it
	if strings.Contains(joined, "Amoxicillin") {
		t.Errorf("depth-2 graph reaches amoxicillin through an unstated link: %s", joined)
	}

	// A later document links a new fact to the stored eGFR through a rec_N ref
	egfr, _ := e.tools.GetFacts(ctx, tenantID, mcp.GetFactsInput{PatientID: patientID, FactTypes: []string{"FACT_LAB"}, TagsAny: []string{"LAB_RENAL_FUNCTION"}})
	var egfrID string
	for _, f := range egfr.Facts {
		if strings.Contains(f.RawName, "eGFR") {
			egfrID = f.FactID
		}
	}
	followUp := `{"source_type":"prescription_image","facts":[{"id":"acn_med_001","fact_type":"FACT_MEDICATION",
		"raw_name":"Nitrofurantoin 100mg BID x5 days","data":{"drug_name_raw":"Nitrofurantoin","dose_value":100,"dose_unit":"mg","frequency":"BID"},
		"tags":["FACT_MEDICATION","MEDCLASS_ANTIBIOTIC","ORGAN_GU","ORGAN_RENAL","ASSERT_PRESENT","TEMP_CURRENT"],"confidence":0.96,
		"links":[{"target":"rec_1","relationship":"caution_due_to","rationale":"reduced efficacy and toxicity at low eGFR"}]}]}`
	_, out2 := ingestWithRefs(t, e, tenantID, patientID, followUp, received.Add(48*time.Hour),
		map[string]clinical.ExistingRef{"rec_1": {FactID: egfrID, FactType: "FACT_LAB"}})
	if len(out2.Links) != 1 {
		t.Fatalf("cross-document links = %d", len(out2.Links))
	}
	incoming, _ := e.tools.GetRelatedFacts(ctx, tenantID, mcp.GetRelatedFactsInput{PatientID: patientID, FactID: egfrID,
		Direction: "incoming", LinkTypes: []string{"caution_due_to"}})
	if len(incoming.Links) != 2 {
		t.Errorf("caution_due_to links into eGFR = %d, want 2 (metformin, nitrofurantoin)", len(incoming.Links))
	}

	// Correcting the eGFR keeps its links: they resolve to the new version
	err = e.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		_, err := e.facts.InsertFacts(ctx, tx, tenantID, patientID, mustSourceOf(t, e, tenantID, egfrID), []clinical.NewFact{{
			TS: received, FactType: "FACT_LAB", RawName: "eGFR 33 (corrected)", Tags: []string{"FACT_LAB", "LAB_RENAL_FUNCTION", "ORGAN_RENAL"},
			Confidence: 1, Data: map[string]interface{}{"test_name": "eGFR", "value": 33.0}, SupersedesFactID: egfrID,
			Assertion: clinical.AssertionPresent,
		}})
		return err
	})
	if err != nil {
		t.Fatalf("correct eGFR: %v", err)
	}
	corrected, _ := e.tools.GetFacts(ctx, tenantID, mcp.GetFactsInput{PatientID: patientID, TagsAny: []string{"LAB_RENAL_FUNCTION"}, IncludeLinks: true})
	var newID string
	for _, f := range corrected.Facts {
		if strings.Contains(f.RawName, "corrected") {
			newID = f.FactID
		}
	}
	into := 0
	for _, l := range corrected.Links {
		if l.TargetFactID == newID {
			into++
		}
		if l.TargetFactID == egfrID || l.SourceFactID == egfrID {
			t.Errorf("link still points at superseded fact: %+v", l)
		}
	}
	if newID == "" || into != 3 { // 2 caution_due_to + 1 manifested_by from CKD
		t.Errorf("links into corrected eGFR = %d", into)
	}

	// Links are tenant-isolated and append-only
	other := createTenant(t, e)
	var visible int
	e.db.WithTenant(ctx, other, func(tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT COUNT(*) FROM fact_link WHERE patient_id = $1`, patientID).Scan(&visible)
	})
	if visible != 0 {
		t.Errorf("RLS leak: other tenant sees %d links", visible)
	}
	if _, err := e.db.Exec(ctx, `UPDATE fact_link SET confidence = 0.1 WHERE tenant_id = $1`, tenantID); err == nil ||
		!strings.Contains(err.Error(), "append-only") {
		t.Errorf("fact_link update error = %v", err)
	}

	var linksStored int
	e.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT COALESCE(SUM(links_stored), 0) FROM extraction_log WHERE tenant_id = $1`, tenantID).Scan(&linksStored)
	})
	if linksStored != 8 {
		t.Errorf("extraction_log links_stored = %d, want 8", linksStored)
	}
}

func mustSourceOf(t *testing.T, e *env, tenantID, factID string) string {
	t.Helper()
	var sourceID string
	err := e.db.WithTenant(context.Background(), tenantID, func(tx db.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT source_id::text FROM patient_fact WHERE fact_id = $1`, factID).Scan(&sourceID)
	})
	if err != nil {
		t.Fatal(err)
	}
	return sourceID
}

// Ensure sql is linked for driver registration in this package
var _ = sql.ErrNoRows
