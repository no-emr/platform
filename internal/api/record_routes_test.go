package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/no-emr/platform/internal/ingest"
)

func TestRecordRoutes_ListAndDownload(t *testing.T) {
	e := newEnv(t)
	e.server.deps.Records = &fakeRecords{}
	png := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, make([]byte, 16)...)
	base := "/v1/patients/" + patientID
	if w := e.do("POST", base+"/documents", "ingest-key", "image/png", png); w.Code != http.StatusAccepted {
		t.Fatalf("upload = %d %s", w.Code, w.Body)
	}
	src := e.sources.created[0]

	if w := e.do("GET", "/v1/patients", "read-key", "", nil); w.Code != 200 || !strings.Contains(w.Body.String(), patientID) {
		t.Errorf("list patients = %d %s", w.Code, w.Body)
	}
	if w := e.do("GET", "/v1/patients?limit=500", "read-key", "", nil); w.Code != 400 {
		t.Errorf("limit over 200 = %d", w.Code)
	}
	if w := e.do("GET", base+"/documents", "read-key", "", nil); w.Code != 200 || !strings.Contains(w.Body.String(), src.ID) ||
		!strings.Contains(w.Body.String(), `"has_original":true`) {
		t.Errorf("list documents = %d %s", w.Code, w.Body)
	}
	if w := e.do("GET", base+"/documents?sort=x", "read-key", "", nil); w.Code != 400 {
		t.Errorf("unknown parameter = %d", w.Code)
	}

	// The original comes back unchanged, as a download
	w := e.do("GET", base+"/documents/"+src.ID+"/content", "read-key", "", nil)
	if w.Code != 200 || w.Body.String() != string(png) || w.Header().Get("Content-Type") != "image/png" ||
		!strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("content = %d %v", w.Code, w.Header())
	}
	// An ingest-only key cannot download; another patient's path does not find the document
	if w := e.do("GET", base+"/documents/"+src.ID+"/content", "ingest-key", "", nil); w.Code != http.StatusForbidden {
		t.Errorf("ingest key download = %d", w.Code)
	}
	other := "/v1/patients/22222222-2222-2222-2222-222222222222/documents/" + src.ID + "/content"
	if w := e.do("GET", other, "read-key", "", nil); w.Code != 404 {
		t.Errorf("other patient = %d", w.Code)
	}
	// A structured entry has no file
	e.sources.created[0].StorageURI = "inline:extraction_log"
	if w := e.do("GET", base+"/documents/"+src.ID+"/content", "read-key", "", nil); w.Code != 404 || !strings.Contains(w.Body.String(), "NO_ORIGINAL") {
		t.Errorf("structured entry = %d %s", w.Code, w.Body)
	}

	if w := e.do("GET", "/v1/tags?search=renal", "read-key", "", nil); w.Code != 200 || !strings.Contains(w.Body.String(), "renal") {
		t.Errorf("tags = %d %s", w.Code, w.Body)
	}
	if w := e.do("GET", "/v1/tags?serch=renal", "read-key", "", nil); w.Code != 400 {
		t.Errorf("mistyped tag filter = %d", w.Code)
	}
}

func TestRecordRoutes_Writes(t *testing.T) {
	e := newEnv(t)
	base := "/v1/patients/" + patientID
	fact := "33333333-3333-3333-3333-333333333333"

	w := e.do("POST", base+"/facts/"+fact+"/corrections", "write-key", "application/json",
		[]byte(`{"reason":"dose misread","data":{"dose_value":1000}}`))
	if w.Code != http.StatusCreated || e.writer.reason != "dose misread" || e.writer.replace.Data["dose_value"] != float64(1000) ||
		e.writer.replace.RawName != "" || e.writer.actor.Origin != ingest.OriginAPI || e.writer.actor.ID != "key:k4" {
		t.Errorf("correction = %d %s; %+v", w.Code, w.Body, e.writer)
	}
	if w := e.do("POST", base+"/facts/"+fact+"/corrections", "write-key", "application/json", []byte(`{"reason":"x","dose":1}`)); w.Code != 400 {
		t.Errorf("unknown field = %d %s", w.Code, w.Body)
	}
	if w := e.do("POST", base+"/facts/"+fact+"/corrections", "read-key", "application/json", []byte(`{"reason":"x"}`)); w.Code != http.StatusForbidden {
		t.Errorf("read key correction = %d", w.Code)
	}
	e.writer.err = ingest.ErrNotFound
	if w := e.do("POST", base+"/facts/"+fact+"/corrections", "write-key", "application/json", []byte(`{"reason":"x"}`)); w.Code != 404 {
		t.Errorf("missing fact = %d", w.Code)
	}
	e.writer.err = nil

	if w := e.do("POST", base+"/links", "ingest-key", "application/json",
		[]byte(`{"source_fact_id":"`+fact+`","target_fact_id":"`+fact+`","link_type":"indicated_for"}`)); w.Code != http.StatusCreated ||
		!strings.Contains(w.Body.String(), "l1") {
		t.Errorf("link = %d %s", w.Code, w.Body)
	}
	if w := e.do("POST", base+"/links/"+fact+"/retraction", "write-key", "application/json", []byte(`{"reason":" "}`)); w.Code != 422 {
		t.Errorf("retraction without reason = %d", w.Code)
	}
	if w := e.do("POST", base+"/links/"+fact+"/retraction", "write-key", "application/json", []byte(`{"reason":"wrong"}`)); w.Code != http.StatusCreated ||
		e.writer.reason != "wrong" {
		t.Errorf("retraction = %d %s", w.Code, w.Body)
	}
}
