//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/no-emr/platform/internal/erase"
	"github.com/no-emr/platform/pkg/events"
)

// outboxEvents returns a tenant's events still in the outbox, oldest first
func outboxEvents(t *testing.T, p *people, tenantID string) []map[string]interface{} {
	t.Helper()
	rows, err := p.e.db.Query(context.Background(), `SELECT payload FROM event_outbox WHERE tenant_id = $1 ORDER BY id`, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []map[string]interface{}
	for rows.Next() {
		var payload []byte
		if err := rows.Scan(&payload); err != nil {
			t.Fatal(err)
		}
		var m map[string]interface{}
		if err := json.Unmarshal(payload, &m); err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	return out
}

func ofType(evs []map[string]interface{}, types ...string) []map[string]interface{} {
	var out []map[string]interface{}
	for _, e := range evs {
		if slices.Contains(types, e["type"].(string)) {
			out = append(out, e)
		}
	}
	return out
}

func TestOwnershipEvents(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	p := newPeople(t, e)
	alice, bob := p.token("oe-alice"), p.token("oe-bob")
	// fillRecord accepts a held document, grants bob viewer access and ends it
	patientID, _, _ := fillRecord(t, p, alice, bob)
	base := "/v1/patients/" + patientID
	tenantID := tenantOf(t, e, patientID)
	aliceID := p.json(alice, "GET", "/v1/me", "")["principal_id"].(string)
	bobID := p.json(bob, "GET", "/v1/me", "")["principal_id"].(string)

	// Two shares: one ended by the owner, one ended by removing the document it cites
	expires := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	first := p.json(alice, "POST", base+"/shares", `{"expires_at":"`+expires+`","passcode":"483920"}`)["share_id"].(string)
	if w := p.do("", "POST", "/v1/shares/"+first+"/open", "application/json", []byte(`{"passcode":"483920","viewer_name":"Dr. Secret Name"}`)); w.Code != 200 {
		t.Fatalf("open = %d", w.Code)
	}
	if w := p.do("", "POST", "/v1/shares/"+first+"/open", "application/json", []byte(`{"passcode":"000000"}`)); w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong passcode = %d", w.Code)
	}
	p.json(alice, "POST", base+"/shares/"+first+"/revocation", "")
	second := p.json(alice, "POST", base+"/shares", `{"expires_at":"`+expires+`"}`)["share_id"].(string)
	var sourceID string
	if err := e.db.QueryRow(ctx, `SELECT source_id::text FROM share_source WHERE share_id = $1 LIMIT 1`, second).Scan(&sourceID); err != nil {
		t.Fatal(err)
	}
	if w := p.do(alice, "DELETE", base+"/documents/"+sourceID, "", nil); w.Code != 200 {
		t.Fatalf("remove = %d %s", w.Code, w.Body)
	}
	if w := p.do(alice, "DELETE", base+"/documents/"+sourceID, "", nil); w.Code != 200 {
		t.Fatalf("repeat remove = %d", w.Code)
	}

	evs := outboxEvents(t, p, tenantID)
	var got []string
	for _, ev := range ofType(evs, events.Types[6:]...) {
		got = append(got, ev["type"].(string))
	}
	want := []string{"inbox.accepted", "grant.created", "grant.revoked", "share.created", "share.opened", "share.revoked",
		"share.created", "share.revoked", "document.removed"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("events = %v\nwant     %v", got, want)
	}
	for _, ev := range evs {
		if ev["tenant_id"] != tenantID || ev["event_id"] == "" {
			t.Errorf("envelope = %v", ev)
		}
	}
	grants := ofType(evs, "grant.created", "grant.revoked")
	for _, g := range grants {
		if g["principal_id"] != bobID || g["role"] != "viewer" || g["patient_id"] != patientID || g["by"] != "principal:"+aliceID {
			t.Errorf("grant event = %v", g)
		}
	}
	shares := ofType(evs, "share.created", "share.opened", "share.revoked")
	if shares[0]["share_id"] != first || shares[0]["expires_at"] == nil || shares[1]["by"] != "share:"+first ||
		shares[2]["reason"] != "ended" || shares[4]["share_id"] != second || shares[4]["reason"] != "document_removed" {
		t.Errorf("share events = %v", shares)
	}
	removed := ofType(evs, "document.removed")[0]
	if removed["source_id"] != sourceID || removed["facts_removed"].(float64) < 1 {
		t.Errorf("document.removed = %v", removed)
	}
	// IDs only: no passcode, no typed name, no clinical content
	raw, _ := json.Marshal(evs)
	for _, secret := range []string{"483920", "Secret Name", "Penicillin", "Metformin", "Test Person"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("an event carries %q", secret)
		}
	}

	// Deletion requested, cancelled, requested again, then erased
	confirm := []byte(`{"confirm_patient_id":"` + patientID + `"}`)
	if w := p.do(alice, "POST", base+"/deletion", "application/json", confirm); w.Code != http.StatusAccepted {
		t.Fatalf("request = %d", w.Code)
	}
	if w := p.do(alice, "POST", base+"/deletion", "application/json", confirm); w.Code == http.StatusAccepted {
		t.Fatalf("second request while pending = %d", w.Code)
	}
	if w := p.do(alice, "DELETE", base+"/deletion", "", nil); w.Code != http.StatusNoContent {
		t.Fatalf("cancel = %d", w.Code)
	}
	if w := p.do(alice, "POST", base+"/deletion", "application/json", confirm); w.Code != http.StatusAccepted {
		t.Fatalf("request again = %d", w.Code)
	}
	deletion := ofType(outboxEvents(t, p, tenantID), "deletion.requested", "deletion.cancelled")
	if len(deletion) != 3 || deletion[0]["type"] != "deletion.requested" || deletion[1]["type"] != "deletion.cancelled" ||
		deletion[0]["erase_after"] == nil || deletion[1]["erase_after"] != nil {
		t.Fatalf("deletion events = %v", deletion)
	}

	pub := &batchProducer{}
	eraser := erase.New(e.db, p.artifacts, p.tenants, time.Hour).WithPublisher(pub)
	if _, err := e.db.Exec(ctx, `UPDATE record_deletion SET requested_at = NOW() - interval '2 hours', erase_after = NOW() - interval '1 hour' WHERE tenant_id = $1`, tenantID); err != nil {
		t.Fatal(err)
	}
	if n, err := eraser.Sweep(ctx); err != nil || n != 1 {
		t.Fatalf("sweep = %d %v", n, err)
	}
	var erased *events.Envelope
	for _, m := range pub.capturingProducer.msgs {
		if env, err := events.Decode(m); err == nil && env.TenantID == tenantID {
			erased = env
		}
	}
	if erased == nil || erased.Type != events.TypeRecordErased {
		t.Errorf("record.erased = %+v", erased)
	}
}
