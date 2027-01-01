//go:build integration

package integration

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/no-emr/platform/internal/access"
	"github.com/no-emr/platform/internal/api"
	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/erase"
	"github.com/no-emr/platform/internal/export"
	"github.com/no-emr/platform/internal/inbox"
	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/internal/mcp"
	"github.com/no-emr/platform/internal/share"
	"github.com/no-emr/platform/internal/tenant"
	"github.com/no-emr/platform/pkg/db"
	"github.com/no-emr/platform/pkg/storage"
	"github.com/no-emr/platform/pkg/vault"
)

// people is the API as signed-in people use it, on one host
type people struct {
	t         *testing.T
	e         *env
	server    *api.Server
	issuer    *signer
	artifacts *vault.ArtifactStore
	tenants   *tenant.Service
	exports   *export.Service
	eraser    *erase.Service
	jobs      *capturingProducer
	verifier  *access.Verifier
	access    *access.Service
}

func newPeople(t *testing.T, e *env) *people {
	t.Helper()
	gin.SetMode(gin.TestMode)
	tenants := tenant.NewStore(e.db)
	fs, _ := storage.NewFileStore(t.TempDir())
	artifacts := vault.NewArtifactStore(fs, e.vault)
	svc := tenant.NewService(tenants).WithKeys(e.vault).WithArtifacts(artifacts)
	issuer, verifier := newSigner(t)
	jobs := &capturingProducer{}
	exports := export.New(e.db, e.vault, artifacts, e.ontology.Version, time.Hour)
	accessSvc := access.NewService(e.db, svc)
	patients := e.patients.WithSealer(e.vault)
	server := api.NewServer(api.Deps{Tenants: svc, Keys: tenants, Access: accessSvc, SignIn: verifier,
		Patients: patients, Sources: e.sources.WithSealer(e.vault), Facts: e.facts, Records: e.tools,
		Writer: ingest.NewWriteService(e.db, e.facts, e.ontology).WithSealer(e.vault), Artifacts: artifacts,
		Exports: exports, Imports: export.NewImporter(e.db, e.vault, artifacts, svc, accessSvc, 64<<20),
		Erase:    erase.New(e.db, artifacts, svc, time.Hour),
		Shares:   share.New(e.facts).WithLinks(e.db, artifacts, accessSvc),
		Inbox:    inbox.New(e.db, e.vault),
		Producer: jobs, MaxUploadBytes: 1 << 20})
	return &people{t: t, e: e, server: server, issuer: issuer, artifacts: artifacts, tenants: svc, exports: exports,
		eraser: erase.New(e.db, artifacts, svc, time.Hour), jobs: jobs, verifier: verifier, access: accessSvc}
}

func (p *people) token(name string) string { return p.issuer.token(name, "noemr-test", time.Hour) }

func (p *people) do(token, method, path, contentType string, body []byte) *httptest.ResponseRecorder {
	p.t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	w := httptest.NewRecorder()
	p.server.Handler().ServeHTTP(w, req)
	return w
}

func (p *people) json(token, method, path, body string) map[string]interface{} {
	p.t.Helper()
	w := p.do(token, method, path, "application/json", []byte(body))
	if w.Code >= 300 {
		p.t.Fatalf("%s %s = %d %s", method, path, w.Code, w.Body)
	}
	var m map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &m)
	return m
}

func (p *people) upload(token, patientID, name string, content []byte) string {
	p.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", name)
	fw.Write(content)
	mw.Close()
	w := p.do(token, "POST", "/v1/patients/"+patientID+"/documents", mw.FormDataContentType(), buf.Bytes())
	if w.Code != http.StatusAccepted {
		p.t.Fatalf("upload = %d %s", w.Code, w.Body)
	}
	var m map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &m)
	return m["source_id"].(string)
}

// fillRecord gives a new record one of everything an export carries
func fillRecord(t *testing.T, p *people, owner, viewer string) (patientID, sourceID string, original []byte) {
	ctx := context.Background()
	patientID = p.json(owner, "POST", "/v1/patients", `{"role":"owner","date_of_birth":"1970-02-03","sex":"female"}`)["patient_id"].(string)
	base := "/v1/patients/" + patientID
	tenantID := tenantOf(t, p.e, patientID)
	if err := p.e.patients.WithSealer(p.e.vault).AddIdentifier(ctx, tenantID, patientID, "phone", "+15550100991"); err != nil {
		t.Fatal(err)
	}
	original = []byte("%PDF-1.4\n% synthetic test document\n")
	sourceID = p.upload(owner, patientID, "lab.pdf", original)
	res := p.json(owner, "POST", base+"/facts", `{"facts":[
		{"local_id":"a","fact_type":"FACT_ALLERGY","raw_name":"Penicillin - rash","assertion":"present","status":"active","data":{"allergen":"Penicillin","reaction":"rash"},"tags":["FACT_ALLERGY"],"confidence":0.95},
		{"local_id":"m","fact_type":"FACT_MEDICATION","raw_name":"Metformin 500 mg","assertion":"present","status":"active","data":{"drug_name_raw":"Metformin","dose_value":500,"dose_unit":"mg"},"tags":["FACT_MEDICATION"],"confidence":0.9}]}`)
	ids := res["fact_ids"].([]interface{})
	p.json(owner, "POST", base+"/links", `{"source_fact_id":"`+ids[1].(string)+`","target_fact_id":"`+ids[0].(string)+`","link_type":"caution_due_to","rationale":"noted together"}`)
	p.json(owner, "POST", base+"/facts/"+ids[1].(string)+"/corrections", `{"reason":"dose as written on the label","data":{"drug_name_raw":"Metformin","dose_value":850,"dose_unit":"mg"}}`)
	p.json(owner, "POST", base+"/facts/"+ids[0].(string)+"/reviews", `{"decision":"confirmed"}`)
	if w := p.do(owner, "PUT", base+"/name", "application/json", []byte(`{"name":"Test Person"}`)); w.Code != http.StatusNoContent {
		t.Fatalf("set name = %d", w.Code)
	}
	// A file forwarded from an unknown sender, held and then accepted
	key, _, err := p.tenants.CreateAPIKey(ctx, tenantID, "forwarder", []string{"ingest"})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "note.txt")
	fw.Write([]byte("synthetic forwarded note"))
	mw.WriteField("sender", "unknown")
	mw.Close()
	w := p.do(key, "POST", base+"/documents", mw.FormDataContentType(), buf.Bytes())
	var heldResp map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &heldResp)
	p.json(owner, "POST", base+"/inbox/"+heldResp["source_id"].(string)+"/acceptance", "")
	viewerID := p.json(viewer, "GET", "/v1/me", "")["principal_id"].(string)
	grant := p.json(owner, "POST", base+"/grants", `{"principal_id":"`+viewerID+`","role":"viewer"}`)["grant_id"].(string)
	p.json(viewer, "GET", base+"/facts", "")
	p.json(owner, "POST", base+"/grants/"+grant+"/revocation", "")
	return patientID, sourceID, original
}

func TestExportHoldsTheWholeRecord(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	p := newPeople(t, e)
	alice, bob, carol := p.token("export-alice"), p.token("export-bob"), p.token("export-carol")
	patientID, sourceID, original := fillRecord(t, p, alice, bob)
	base := "/v1/patients/" + patientID

	// Only the owner exports; a viewer cannot, even while granted
	if w := p.do(bob, "POST", base+"/exports", "", nil); w.Code != http.StatusNotFound {
		t.Errorf("ex-viewer export = %d", w.Code)
	}
	created := p.json(alice, "POST", base+"/exports", "")
	exportID := created["export_id"].(string)
	w := p.do(alice, "GET", base+"/exports/"+exportID, "", nil)
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/zip" || !strings.Contains(w.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("download = %d %v", w.Code, w.Header())
	}
	c, err := export.Read(w.Body.Bytes(), 64<<20)
	if err != nil {
		t.Fatal(err)
	}

	// Every exported table is there, in clear, with no ciphertext or host locations
	// Sources: the upload, the facts write, the correction and the forwarded
	// file; the two writes are logged. Reviews: the correction and a confirmation.
	want := map[string]int{"patient": 1, "patient_identifier": 1, "source_document": 4, "extraction_log": 2,
		"patient_fact": 3, "fact_link": 1, "access_grant": 2, "grant_revocation": 1,
		"fact_review": 2, "document_hold": 1, "hold_release": 1}
	if c.Rows["patient"][0]["name"] != "Test Person" || c.Rows["patient"][0]["name_enc"] != nil {
		t.Errorf("exported patient = %v", c.Rows["patient"][0])
	}
	if l := c.Rows["fact_link"]; len(l) != 1 || l[0]["rationale"] != "noted together" || l[0]["rationale_enc"] != nil {
		t.Errorf("exported link = %v", l)
	}
	for table, n := range want {
		if got := len(c.Rows[table]); got != n {
			t.Errorf("%s rows = %d, want %d", table, got, n)
		}
	}
	if len(c.Rows["access_log"]) < 2 {
		t.Errorf("access log rows = %d", len(c.Rows["access_log"]))
	}
	all, _ := json.Marshal(c.Rows)
	for _, leak := range []string{`\\x`, "tenant_id", "value_hash", "raw_name_enc", "data_enc", "group_key", "payload_enc", "storage_uri\":\"tenants/"} {
		if strings.Contains(string(all), leak) {
			t.Errorf("export contains %s", leak)
		}
	}
	for _, s := range []string{"Penicillin - rash", `"dose_value":850`, "+15550100991", `"issuer":"https://`} {
		if !strings.Contains(string(all), s) {
			t.Errorf("export lacks %s", s)
		}
	}
	if got := c.Documents["documents/"+sourceID]; !bytes.Equal(got, original) {
		t.Errorf("document = %q", got)
	}
	if c.Manifest.Record.PatientID != patientID || c.Manifest.Record.Kind != "individual" || c.Manifest.SchemaVersion < 13 {
		t.Errorf("manifest = %+v", c.Manifest)
	}

	// The export and its download are in the access log
	log := p.do(alice, "GET", base+"/access-log", "", nil).Body.String()
	if !strings.Contains(log, `"resource":"POST /v1/patients/{patient_id}/exports"`) ||
		!strings.Contains(log, `"target_id":"`+exportID+`"`) {
		t.Errorf("access log lacks the export: %s", log)
	}

	// With a passphrase the stored archive is encrypted
	locked := p.json(alice, "POST", base+"/exports", `{"passphrase":"long enough passphrase"}`)
	lw := p.do(alice, "GET", base+"/exports/"+locked["export_id"].(string), "", nil)
	if lw.Header().Get("Content-Type") != "application/octet-stream" || bytes.Contains(lw.Body.Bytes(), []byte("Penicillin")) {
		t.Errorf("passphrase export = %v", lw.Header())
	}
	if zip, err := export.Unlock(lw.Body.Bytes(), "long enough passphrase"); err != nil {
		t.Error(err)
	} else if _, err := export.Read(zip, 64<<20); err != nil {
		t.Error(err)
	}
	if w := p.do(alice, "POST", base+"/exports", "application/json", []byte(`{"passphrase":"short"}`)); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("short passphrase = %d", w.Code)
	}

	// Another record's owner cannot reach this export through their own record
	other := p.json(carol, "POST", "/v1/patients", `{"role":"owner"}`)["patient_id"].(string)
	if w := p.do(carol, "GET", "/v1/patients/"+other+"/exports/"+exportID, "", nil); w.Code != http.StatusNotFound {
		t.Errorf("other record's export = %d", w.Code)
	}

	// An expired export is gone, and the next export removes its file
	if _, err := e.db.Exec(ctx, `UPDATE record_export SET created_at = NOW() - interval '2 hours', expires_at = NOW() - interval '1 hour' WHERE id = $1`, exportID); err != nil {
		t.Fatal(err)
	}
	if w := p.do(alice, "GET", base+"/exports/"+exportID, "", nil); w.Code != http.StatusNotFound {
		t.Errorf("expired export = %d", w.Code)
	}
	p.json(alice, "POST", base+"/exports", "")
	if _, err := p.artifacts.Get(ctx, tenantOf(t, e, patientID), "exports/"+exportID); err == nil {
		t.Error("expired export file is still stored")
	}

	// A provider's records are not exported this way
	clinic := createTenant(t, e)
	clinicPatient, _, _ := e.patients.ResolveByIdentifier(ctx, clinic, "phone", "15550100992")
	if _, err := p.exports.Create(ctx, clinic, clinicPatient, "operator", ""); err != export.ErrNotPersonal {
		t.Errorf("provider export = %v", err)
	}
}

// TestExportCoversEveryTable fails when a table holding tenant data is neither
// exported nor excluded with a reason
func TestExportCoversEveryTable(t *testing.T) {
	e := setup(t)
	rows, err := e.db.Query(context.Background(), `SELECT c.table_name FROM information_schema.columns c
		JOIN information_schema.tables t ON t.table_name = c.table_name AND t.table_schema = c.table_schema
		WHERE c.table_schema = current_schema() AND c.column_name = 'tenant_id' AND t.table_type = 'BASE TABLE'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	exported := map[string]bool{}
	for _, name := range export.Tables() {
		exported[name] = true
	}
	seen := 0
	for rows.Next() {
		var name string
		rows.Scan(&name)
		seen++
		if _, excluded := export.Excluded[name]; !exported[name] && !excluded {
			t.Errorf("table %s holds tenant data but is neither exported nor excluded", name)
		}
	}
	if seen < 15 {
		t.Errorf("found %d tenant tables; the query is wrong", seen)
	}
	// tenants itself is keyed by id
	if _, ok := export.Excluded["tenants"]; !ok {
		t.Error("tenants must be listed")
	}
}

// importArchive posts an archive to POST /v1/imports
func (p *people) importArchive(token string, archive []byte, passphrase string) *httptest.ResponseRecorder {
	p.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("archive", "noemr-export.zip")
	fw.Write(archive)
	if passphrase != "" {
		mw.WriteField("passphrase", passphrase)
	}
	mw.Close()
	return p.do(token, "POST", "/v1/imports", mw.FormDataContentType(), buf.Bytes())
}

// secondHost is a fully migrated, empty host with its own key
func secondHost(t *testing.T, e *env) *env {
	t.Helper()
	ctx := context.Background()
	scratch, migrations := scratchDB(t, e)
	if err := db.NewMigrator(scratch).MigrateUp(ctx, migrations); err != nil {
		t.Fatal(err)
	}
	if err := clinical.SeedOntology(ctx, scratch, e.ontology); err != nil {
		t.Fatal(err)
	}
	kek := make([]byte, 32)
	rand.Read(kek)
	wrapper, _ := vault.NewLocalWrapper(kek)
	keys, err := vault.New(scratch, wrapper, "local://second-host", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	facts := clinical.NewPostgresFactStore(scratch, keys)
	patients := clinical.NewPatientResolver(scratch)
	return &env{db: scratch, ontology: e.ontology, facts: facts, patients: patients,
		sources: ingest.NewStore(scratch), tools: mcp.NewTools(facts, patients, e.ontology), vault: keys}
}

func TestExportImportRoundTrip(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	hostA := newPeople(t, e)
	alice, bob, dave := hostA.token("rt-alice"), hostA.token("rt-bob"), hostA.token("rt-dave")
	patientID, sourceID, original := fillRecord(t, hostA, alice, bob)
	base := "/v1/patients/" + patientID
	exportID := hostA.json(alice, "POST", base+"/exports", `{"passphrase":"a long passphrase here"}`)["export_id"].(string)
	locked := hostA.do(alice, "GET", base+"/exports/"+exportID, "", nil).Body.Bytes()
	first, _ := export.Unlock(locked, "a long passphrase here")
	before, err := export.Read(first, 64<<20)
	if err != nil {
		t.Fatal(err)
	}

	// On the host that still holds the original, the IDs collide
	if w := hostA.importArchive(dave, locked, "a long passphrase here"); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "IMPORT_COLLISION") {
		t.Errorf("import onto the original host = %d %s", w.Code, w.Body)
	}

	// Into an empty host, under new keys
	e2 := secondHost(t, e)
	hostB := newPeople(t, e2)
	alice2 := hostB.token("rt-alice")
	if w := hostB.importArchive(alice2, locked, "the wrong passphrase"); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("wrong passphrase = %d %s", w.Code, w.Body)
	}
	if w := hostB.importArchive(alice2, first[:len(first)/2], ""); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("damaged archive = %d", w.Code)
	}
	w := hostB.importArchive(alice2, locked, "a long passphrase here")
	if w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), `"patient_id":"`+patientID+`"`) || !strings.Contains(w.Body.String(), `"role":"owner"`) {
		t.Fatalf("import = %d %s", w.Code, w.Body)
	}
	if w := hostB.importArchive(alice2, locked, "a long passphrase here"); w.Code != http.StatusConflict {
		t.Errorf("second import = %d", w.Code)
	}

	// The owner reads the restored record: facts, current state and the original
	if body := hostB.do(alice2, "GET", base+"/facts", "", nil).Body.String(); !strings.Contains(body, "Penicillin - rash") || !strings.Contains(body, `"dose_value":850`) {
		t.Errorf("restored facts = %s", body)
	}
	if body := hostB.do(alice2, "GET", base+"/summary", "", nil).Body.String(); !strings.Contains(body, "Metformin") || !strings.Contains(body, "Penicillin") {
		t.Errorf("restored summary = %s", body)
	}
	if got := hostB.do(alice2, "GET", base+"/documents/"+sourceID+"/content", "", nil).Body.Bytes(); !bytes.Equal(got, original) {
		t.Errorf("restored original = %q", got)
	}

	// Old grants are history: on the new host only the importer has access
	tenantB := tenantOf(t, e2, patientID)
	var grants, history int
	e2.db.QueryRow(ctx, `SELECT COUNT(*) FROM access_grant WHERE tenant_id = $1`, tenantB).Scan(&grants)
	e2.db.QueryRow(ctx, `SELECT COUNT(*) FROM imported_history WHERE tenant_id = $1 AND kind = 'grant'`, tenantB).Scan(&history)
	if grants != 1 || history != 2 {
		t.Errorf("grants = %d, imported grant history = %d", grants, history)
	}

	// New keys: the same fact is sealed differently on each host
	var encA, encB []byte
	factID := fmt.Sprint(before.Rows["patient_fact"][0]["fact_id"])
	e.db.QueryRow(ctx, `SELECT raw_name_enc FROM patient_fact WHERE fact_id = $1`, factID).Scan(&encA)
	e2.db.QueryRow(ctx, `SELECT raw_name_enc FROM patient_fact WHERE fact_id = $1`, factID).Scan(&encB)
	if len(encB) == 0 || bytes.Equal(encA, encB) {
		t.Error("the restored fact is not sealed under the new host's keys")
	}

	// The contract: export again, and the clinical content matches exactly
	againID := hostB.json(alice2, "POST", base+"/exports", "")["export_id"].(string)
	after, err := export.Read(hostB.do(alice2, "GET", base+"/exports/"+againID, "", nil).Body.Bytes(), 64<<20)
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"patient", "patient_identifier", "source_document", "extraction_log", "patient_fact", "fact_link"} {
		a, _ := json.Marshal(before.Rows[table])
		b, _ := json.Marshal(after.Rows[table])
		if !bytes.Equal(a, b) {
			t.Errorf("%s changed in the round trip:\n before %s\n after  %s", table, a, b)
		}
	}
	if !reflect.DeepEqual(before.Documents, after.Documents) {
		t.Error("documents changed in the round trip")
	}
	if len(after.Rows["imported_history"]) < len(before.Rows["access_grant"])+len(before.Rows["access_log"]) {
		t.Errorf("imported history = %d entries", len(after.Rows["imported_history"]))
	}

	// A second record on the new host cannot see the restored one
	carol := hostB.token("rt-carol")
	hostB.json(carol, "POST", "/v1/patients", `{"role":"owner"}`)
	if w := hostB.do(carol, "GET", base+"/facts", "", nil); w.Code != http.StatusNotFound {
		t.Errorf("another person reads the restored record = %d", w.Code)
	}
}

func TestOwnerDeletesTheRecord(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	p := newPeople(t, e)
	alice, bob := p.token("del-alice"), p.token("del-bob")
	patientID, sourceID, _ := fillRecord(t, p, alice, bob)
	base := "/v1/patients/" + patientID
	tenantID := tenantOf(t, e, patientID)
	bobID := p.json(bob, "GET", "/v1/me", "")["principal_id"].(string)
	p.json(alice, "POST", base+"/grants", `{"principal_id":"`+bobID+`","role":"caregiver"}`)
	confirm := `{"confirm_patient_id":"` + patientID + `"}`

	// Only the owner, freshly signed in, naming the record again
	if w := p.do(bob, "POST", base+"/deletion", "application/json", []byte(confirm)); w.Code != http.StatusForbidden {
		t.Errorf("caregiver deletion = %d", w.Code)
	}
	if w := p.do(p.issuer.staleToken("del-alice", time.Now().Add(-time.Hour)), "POST", base+"/deletion", "application/json", []byte(confirm)); w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "SIGN_IN_AGAIN") {
		t.Errorf("stale sign-in = %d %s", w.Code, w.Body)
	}
	if w := p.do(alice, "POST", base+"/deletion", "application/json", []byte(`{"confirm_patient_id":"`+sourceID+`"}`)); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("wrong confirmation = %d", w.Code)
	}
	w := p.do(alice, "POST", base+"/deletion", "application/json", []byte(confirm))
	if w.Code != http.StatusAccepted || !strings.Contains(w.Body.String(), "erase_after") {
		t.Fatalf("request = %d %s", w.Code, w.Body)
	}

	// Locked at once: nobody reads or writes, not even the owner; only cancelling works
	for _, who := range []string{alice, bob} {
		if w := p.do(who, "GET", base+"/facts", "", nil); w.Code != http.StatusNotFound {
			t.Errorf("read while deleting = %d", w.Code)
		}
	}
	if w := p.do(alice, "POST", base+"/exports", "", nil); w.Code != http.StatusNotFound {
		t.Errorf("export while deleting = %d", w.Code)
	}
	if w := p.do(bob, "DELETE", base+"/deletion", "", nil); w.Code != http.StatusForbidden {
		t.Errorf("caregiver cancels = %d", w.Code)
	}

	// Cancelling opens the record again, with its grants
	if w := p.do(alice, "DELETE", base+"/deletion", "", nil); w.Code != http.StatusNoContent {
		t.Fatalf("cancel = %d %s", w.Code, w.Body)
	}
	if w := p.do(bob, "GET", base+"/facts", "", nil); w.Code != 200 {
		t.Errorf("caregiver read after cancel = %d", w.Code)
	}
	if w := p.do(alice, "DELETE", base+"/deletion", "", nil); w.Code != http.StatusNotFound {
		t.Errorf("second cancel = %d", w.Code)
	}

	// Before the window ends the sweep leaves it; after, it erases everything
	if w := p.do(alice, "POST", base+"/deletion", "application/json", []byte(confirm)); w.Code != http.StatusAccepted {
		t.Fatalf("second request = %d", w.Code)
	}
	other := p.json(p.token("del-carol"), "POST", "/v1/patients", `{"role":"owner"}`)["patient_id"].(string)
	if n, err := p.eraser.Sweep(ctx); err != nil || n != 0 {
		t.Fatalf("early sweep = %d %v", n, err)
	}
	if _, err := e.db.Exec(ctx, `UPDATE record_deletion SET requested_at = NOW() - interval '2 hours', erase_after = NOW() - interval '1 hour' WHERE tenant_id = $1`, tenantID); err != nil {
		t.Fatal(err)
	}
	if n, err := p.eraser.Sweep(ctx); err != nil || n != 1 {
		t.Fatalf("sweep = %d %v", n, err)
	}
	for _, table := range []string{"tenants", "patient", "patient_fact", "fact_link", "source_document", "patient_identifier",
		"extraction_log", "access_grant", "access_log", "tenant_key", "record_export", "record_deletion"} {
		col := "tenant_id"
		if table == "tenants" {
			col = "id"
		}
		var n int
		if err := e.db.QueryRow(ctx, "SELECT COUNT(*) FROM "+table+" WHERE "+col+" = $1", tenantID).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s rows left = %d %v", table, n, err)
		}
	}
	if _, err := p.artifacts.Get(ctx, tenantID, sourceID); err == nil {
		t.Error("the original file is still stored")
	}
	if n, err := p.eraser.Sweep(ctx); err != nil || n != 0 {
		t.Errorf("repeat sweep = %d %v", n, err)
	}
	// Another record is untouched
	if w := p.do(p.token("del-carol"), "GET", "/v1/patients/"+other+"/facts", "", nil); w.Code != 200 {
		t.Errorf("other record after sweep = %d", w.Code)
	}
}

func TestRemoveOneDocument(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	p := newPeople(t, e)
	alice, bob := p.token("rm-alice"), p.token("rm-bob")
	patientID := p.json(alice, "POST", "/v1/patients", `{"role":"owner"}`)["patient_id"].(string)
	base := "/v1/patients/" + patientID
	tenantID := tenantOf(t, e, patientID)

	// A document with a fact, a correction of it from another source, and a
	// link to a fact from a document that stays
	wrong := p.upload(alice, patientID, "wrong.pdf", []byte("%PDF-1.4\n% someone else's result\n"))
	keep := p.json(alice, "POST", base+"/facts", `{"facts":[{"fact_type":"FACT_CONDITION","raw_name":"Asthma","assertion":"present","status":"active","tags":["FACT_CONDITION"],"confidence":0.9}]}`)
	keepID := keep["fact_ids"].([]interface{})[0].(string)
	tx := func(fn func(dbtx db.Tx) error) {
		if err := e.db.WithTenant(ctx, tenantID, fn); err != nil {
			t.Fatal(err)
		}
	}
	var fromDoc string
	tx(func(dbtx db.Tx) error {
		ids, err := e.facts.InsertFacts(ctx, dbtx, tenantID, patientID, wrong, []clinical.NewFact{{TS: time.Now(), TSSource: "received",
			Assertion: "present", Subject: "patient", Status: "active", FactType: "FACT_MEDICATION", RawName: "Warfarin 5 mg",
			Data: map[string]interface{}{"drug_name_raw": "Warfarin"}, Tags: []string{"FACT_MEDICATION"}, Confidence: 0.9}})
		if err == nil {
			fromDoc = ids[0]
		}
		return err
	})
	corrected := p.json(alice, "POST", base+"/facts/"+fromDoc+"/corrections", `{"reason":"as written","raw_name":"Warfarin 3 mg"}`)["fact_id"].(string)
	p.json(alice, "POST", base+"/links", `{"source_fact_id":"`+corrected+`","target_fact_id":"`+keepID+`","link_type":"caution_due_to"}`)

	// Only the owner removes; the application role cannot delete facts at all
	bobID := p.json(bob, "GET", "/v1/me", "")["principal_id"].(string)
	p.json(alice, "POST", base+"/grants", `{"principal_id":"`+bobID+`","role":"caregiver"}`)
	if w := p.do(bob, "DELETE", base+"/documents/"+wrong, "", nil); w.Code != http.StatusForbidden {
		t.Errorf("caregiver removal = %d", w.Code)
	}
	err := e.db.WithTenant(ctx, tenantID, func(dbtx db.Tx) error {
		_, err := dbtx.Exec(ctx, `DELETE FROM patient_fact WHERE fact_id = $1`, fromDoc)
		return err
	})
	if err == nil {
		t.Error("the application role deleted a fact")
	}

	w := p.do(alice, "DELETE", base+"/documents/"+wrong, "", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"facts_removed":2`) {
		t.Fatalf("remove = %d %s", w.Code, w.Body)
	}
	// Gone: the file, both versions of the fact, the link; the other fact stays
	var facts, links, sources, tombstones int
	e.db.QueryRow(ctx, `SELECT COUNT(*) FROM patient_fact WHERE tenant_id = $1`, tenantID).Scan(&facts)
	e.db.QueryRow(ctx, `SELECT COUNT(*) FROM fact_link WHERE tenant_id = $1`, tenantID).Scan(&links)
	e.db.QueryRow(ctx, `SELECT COUNT(*) FROM source_document WHERE tenant_id = $1 AND id = $2`, tenantID, wrong).Scan(&sources)
	e.db.QueryRow(ctx, `SELECT COUNT(*) FROM document_tombstone WHERE tenant_id = $1 AND source_id = $2`, tenantID, wrong).Scan(&tombstones)
	if facts != 1 || links != 0 || sources != 0 || tombstones != 1 {
		t.Errorf("after removal: facts %d, links %d, sources %d, tombstones %d", facts, links, sources, tombstones)
	}
	var reviews int
	e.db.QueryRow(ctx, `SELECT COUNT(*) FROM fact_review WHERE tenant_id = $1`, tenantID).Scan(&reviews)
	if reviews != 0 {
		t.Errorf("%d reviews of removed facts remain", reviews)
	}
	if body := p.do(alice, "GET", base+"/facts", "", nil).Body.String(); strings.Contains(body, "Warfarin") || !strings.Contains(body, "Asthma") {
		t.Errorf("facts after removal = %s", body)
	}
	if _, err := p.artifacts.Get(ctx, tenantID, wrong); err == nil {
		t.Error("the removed file is still stored")
	}
	// Repeating returns the tombstone; another record cannot remove anything here
	if w := p.do(alice, "DELETE", base+"/documents/"+wrong, "", nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"facts_removed":2`) {
		t.Errorf("repeat removal = %d %s", w.Code, w.Body)
	}
	carol := p.token("rm-carol")
	p.json(carol, "POST", "/v1/patients", `{"role":"owner"}`)
	if w := p.do(carol, "DELETE", base+"/documents/"+wrong, "", nil); w.Code != http.StatusNotFound {
		t.Errorf("another person's removal = %d", w.Code)
	}
	// The tombstone is exported
	id := p.json(alice, "POST", base+"/exports", "")["export_id"].(string)
	c, err := export.Read(p.do(alice, "GET", base+"/exports/"+id, "", nil).Body.Bytes(), 64<<20)
	if err != nil || len(c.Rows["document_tombstone"]) != 1 {
		t.Errorf("exported tombstones = %v %v", c, err)
	}
}
