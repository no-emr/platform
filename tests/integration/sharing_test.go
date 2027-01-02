//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/no-emr/platform/internal/share"
	"github.com/no-emr/platform/pkg/client"
)

func TestVisitSummaryAndSummaryGrants(t *testing.T) {
	e := setup(t)
	p := newPeople(t, e)
	alice, bob := p.token("vs-alice"), p.token("vs-bob")
	patientID := p.json(alice, "POST", "/v1/patients", `{"role":"owner"}`)["patient_id"].(string)
	base := "/v1/patients/" + patientID
	p.json(alice, "POST", base+"/facts", `{"facts":[
		{"fact_type":"FACT_ALLERGY","raw_name":"NKDA","assertion":"absent","data":{"allergen":"drugs"},"tags":["FACT_ALLERGY"],"confidence":0.9},
		{"fact_type":"FACT_MEDICATION","raw_name":"Metformin 500 mg","assertion":"present","status":"active","data":{"drug_name_raw":"Metformin","dose_value":500,"dose_unit":"mg"},"tags":["FACT_MEDICATION"],"confidence":0.9}]}`)
	p.json(alice, "POST", base+"/facts", `{"facts":[
		{"fact_type":"FACT_MEDICATION","raw_name":"Metformin 850 mg","assertion":"present","status":"active","data":{"drug_name_raw":"Metformin","dose_value":850,"dose_unit":"mg"},"tags":["FACT_MEDICATION"],"confidence":0.9}]}`)

	var s share.Summary
	w := p.do(alice, "GET", base+"/visit-summary", "", nil)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &s) != nil {
		t.Fatalf("visit summary = %d %s", w.Code, w.Body)
	}
	states := map[string]share.Section{}
	for _, sec := range s.Sections {
		states[sec.Key] = sec
	}
	if states["allergies"].State != share.StateNoneKnown || states["conditions"].State != share.StateNotRecorded {
		t.Errorf("states = %+v", states)
	}
	meds := states["medications"]
	if meds.State != share.StateRecorded || len(meds.Items) != 1 || meds.Items[0].RawName != "Metformin 850 mg" ||
		len(meds.Items[0].AlsoRecorded) != 1 || meds.Items[0].AlsoRecorded[0].RawName != "Metformin 500 mg" {
		t.Errorf("medications = %+v", meds)
	}

	// A summary grant opens the visit summary and nothing else
	bobID := p.json(bob, "GET", "/v1/me", "")["principal_id"].(string)
	p.json(alice, "POST", base+"/grants", `{"principal_id":"`+bobID+`","role":"viewer","scope":"summary"}`)
	if w := p.do(bob, "GET", base+"/visit-summary", "", nil); w.Code != 200 {
		t.Errorf("summary grant, visit summary = %d", w.Code)
	}
	for _, path := range []string{"/facts", "/summary", "/timeline", "/documents"} {
		if w := p.do(bob, "GET", base+path, "", nil); w.Code != http.StatusForbidden {
			t.Errorf("summary grant, %s = %d", path, w.Code)
		}
	}
	// And the read is logged
	if body := p.do(alice, "GET", base+"/access-log", "", nil).Body.String(); !strings.Contains(body, `"action":"read_summary"`) {
		t.Errorf("access log = %s", body)
	}
}

func TestShareLinks(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	p := newPeople(t, e)
	alice, bob := p.token("sh-alice"), p.token("sh-bob")
	patientID, sourceID, original := fillRecord(t, p, alice, bob)
	base := "/v1/patients/" + patientID
	tenantID := tenantOf(t, e, patientID)
	var allergyID string
	e.db.QueryRow(ctx, `SELECT fact_id::text FROM patient_fact WHERE tenant_id = $1 AND fact_type = 'FACT_ALLERGY'`, tenantID).Scan(&allergyID)
	expires := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)

	// Only the owner or custodian shares, with an end date
	bobID := p.json(bob, "GET", "/v1/me", "")["principal_id"].(string)
	p.json(alice, "POST", base+"/grants", `{"principal_id":"`+bobID+`","role":"caregiver"}`)
	if w := p.do(bob, "POST", base+"/shares", "application/json", []byte(`{"expires_at":"`+expires+`"}`)); w.Code != http.StatusForbidden {
		t.Errorf("caregiver share = %d", w.Code)
	}
	for _, body := range []string{`{}`, `{"expires_at":"` + time.Now().Add(60*24*time.Hour).UTC().Format(time.RFC3339) + `"}`,
		`{"expires_at":"` + expires + `","passcode":"123"}`} {
		if w := p.do(alice, "POST", base+"/shares", "application/json", []byte(body)); w.Code != http.StatusUnprocessableEntity {
			t.Errorf("share %s = %d %s", body, w.Code, w.Body)
		}
	}

	// The owner leaves the allergy out after previewing
	created := p.json(alice, "POST", base+"/shares", `{"expires_at":"`+expires+`","passcode":"483920","leave_out":["`+allergyID+`"]}`)
	shareID, key := created["share_id"].(string), created["key"].(string)
	if key == "" || created["left_out"].(float64) != 1 {
		t.Fatalf("created = %v", created)
	}
	// The key is not stored anywhere
	var found int
	e.db.QueryRow(ctx, `SELECT COUNT(*) FROM share WHERE passcode_hash LIKE '%' || $1 || '%' OR id::text = $1`, key).Scan(&found)
	if found != 0 {
		t.Error("the share key is stored")
	}

	open := func(body string) *httptest.ResponseRecorder {
		return p.do("", "POST", "/v1/shares/"+shareID+"/open", "application/json", []byte(body))
	}
	// Without sign-in, with the passcode, the viewer gets a copy only the key opens
	w := open(`{"passcode":"483920","viewer_name":"Dr. Test"}`)
	if w.Code != 200 || bytes.Contains(w.Body.Bytes(), []byte("Metformin")) {
		t.Fatalf("open = %d", w.Code)
	}
	c, err := share.OpenCopy(key, shareID, w.Body.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if c.Summary.LeftOut != 1 || strings.Contains(mustJSON(c.Summary), "Penicillin") || !strings.Contains(mustJSON(c.Summary), "Metformin") {
		t.Errorf("shared summary = %s", mustJSON(c.Summary))
	}
	// New facts do not appear in a share already sent
	p.json(alice, "POST", base+"/facts", `{"facts":[{"fact_type":"FACT_CONDITION","raw_name":"Asthma","assertion":"present","status":"active","tags":["FACT_CONDITION"],"confidence":0.9}]}`)
	again, _ := share.OpenCopy(key, shareID, open(`{"passcode":"483920"}`).Body.Bytes())
	if again == nil || strings.Contains(mustJSON(again.Summary), "Asthma") {
		t.Error("the share changed after it was made")
	}
	// The opening is logged, with the name the viewer typed
	if log := p.do(alice, "GET", base+"/access-log", "", nil).Body.String(); !strings.Contains(log, `"actor":"share:`+shareID+`"`) || !strings.Contains(log, `"viewer_name":"Dr. Test"`) {
		t.Errorf("access log = %s", log)
	}

	// No passcode at all is asked for, not counted: a viewer page tries first
	for i := 0; i < 6; i++ {
		if w := open(`{}`); w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "PASSCODE_REQUIRED") {
			t.Fatalf("no passcode = %d %s", w.Code, w.Body)
		}
	}
	if created["view_path"] != "/s/"+shareID {
		t.Errorf("view_path = %v", created["view_path"])
	}
	// Wrong passcodes count for the life of the share, then the link is disabled
	for i := 0; i < 4; i++ {
		if w := open(`{"passcode":"000000"}`); w.Code != http.StatusUnauthorized {
			t.Errorf("wrong passcode %d = %d", i, w.Code)
		}
	}
	if w := open(`{"passcode":"000000"}`); w.Code != http.StatusGone {
		t.Errorf("fifth wrong passcode = %d", w.Code)
	}
	if w := open(`{"passcode":"483920"}`); w.Code != http.StatusGone {
		t.Errorf("right passcode after disabling = %d", w.Code)
	}
	list := p.do(alice, "GET", base+"/shares", "", nil).Body.String()
	if !strings.Contains(list, `"state":"disabled"`) || !strings.Contains(list, `"failed_passcodes":5`) {
		t.Errorf("shares = %s", list)
	}

	// Expiry, ending and document removal each stop a link
	plain := func() (string, string) {
		c := p.json(alice, "POST", base+"/shares", `{"expires_at":"`+expires+`"}`)
		return c["share_id"].(string), c["key"].(string)
	}
	soon := p.json(alice, "POST", base+"/shares", `{"expires_at":"`+time.Now().Add(2*time.Second).UTC().Format(time.RFC3339Nano)+`"}`)
	expired := soon["share_id"].(string)
	if w := p.do("", "POST", "/v1/shares/"+expired+"/open", "", nil); w.Code != 200 {
		t.Errorf("share before expiry = %d", w.Code)
	}
	time.Sleep(2100 * time.Millisecond)
	if w := p.do("", "POST", "/v1/shares/"+expired+"/open", "", nil); w.Code != http.StatusNotFound {
		t.Errorf("expired share = %d %s", w.Code, w.Body)
	}
	ended, _ := plain()
	p.json(alice, "POST", base+"/shares/"+ended+"/revocation", "")
	if w := p.do("", "POST", "/v1/shares/"+ended+"/open", "", nil); w.Code != http.StatusNotFound {
		t.Errorf("ended share = %d", w.Code)
	}
	cited, citedKey := plain()
	copyWith, err := share.OpenCopy(citedKey, cited, p.do("", "POST", "/v1/shares/"+cited+"/open", "", nil).Body.Bytes())
	if err != nil || citedSource(copyWith) == "" {
		t.Fatalf("copy = %v %v", copyWith, err)
	}
	_, _ = sourceID, original // the upload has no facts of its own, so no copy cites it
	if w := p.do(alice, "DELETE", base+"/documents/"+citedSource(copyWith), "", nil); w.Code != 200 {
		t.Fatalf("remove cited document = %d %s", w.Code, w.Body)
	}
	if w := p.do("", "POST", "/v1/shares/"+cited+"/open", "", nil); w.Code != http.StatusNotFound {
		t.Errorf("share after its document was removed = %d", w.Code)
	}
	if _, err := p.artifacts.Get(ctx, tenantID, "shares/"+cited); err == nil {
		t.Error("the share copy of a removed document is still stored")
	}

	// Another record's owner cannot list or end this record's shares through their own record
	carol := p.token("sh-carol")
	carolRecord := p.json(carol, "POST", "/v1/patients", `{"role":"owner"}`)["patient_id"].(string)
	if w := p.do(carol, "POST", "/v1/patients/"+carolRecord+"/shares/"+cited+"/revocation", "", nil); w.Code != http.StatusNotFound {
		t.Errorf("ending another record's share = %d", w.Code)
	}
	if body := p.do(carol, "GET", "/v1/patients/"+carolRecord+"/shares", "", nil).Body.String(); strings.Contains(body, shareID) {
		t.Errorf("another record lists this share: %s", body)
	}
	if w := p.do(carol, "GET", base+"/shares", "", nil); w.Code != http.StatusNotFound {
		t.Errorf("listing a record without a grant = %d", w.Code)
	}
	// The Go client opens a link the same way
	srv := httptest.NewServer(p.server.Handler())
	defer srv.Close()
	cl := client.New(srv.URL, srv.Client())
	live0, liveKey := plain()
	data, err := cl.OpenShare(ctx, live0, "", "")
	if err != nil {
		t.Fatalf("client open: %v", err)
	}
	if _, err := share.OpenCopy(liveKey, live0, data); err != nil {
		t.Errorf("client copy: %v", err)
	}
	// A link to another record's share ID shows nothing; a made-up one neither
	if w := p.do("", "POST", "/v1/shares/00000000-0000-0000-0000-000000000001/open", "", nil); w.Code != http.StatusNotFound {
		t.Errorf("unknown share = %d", w.Code)
	}
	// A locked record's links stop
	live, _ := plain()
	if w := p.do(alice, "POST", base+"/deletion", "application/json", []byte(`{"confirm_patient_id":"`+patientID+`"}`)); w.Code != http.StatusAccepted {
		t.Fatalf("delete = %d", w.Code)
	}
	if w := p.do("", "POST", "/v1/shares/"+live+"/open", "", nil); w.Code != http.StatusNotFound {
		t.Errorf("share of a record being deleted = %d", w.Code)
	}
}

// citedSource is a document the copy cites
func citedSource(c *share.Copy) string {
	for _, sec := range c.Summary.Sections {
		for _, it := range sec.Items {
			return it.SourceID
		}
	}
	return ""
}

func mustJSON(v interface{}) string {
	b, _ := json.Marshal(v)
	return string(b)
}
