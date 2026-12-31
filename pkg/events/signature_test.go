package events

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestSignature(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	body := []byte(`{"type":"facts.recorded"}`)
	header := Sign("whsec_a", now, body)
	if err := VerifySignature("whsec_a", header, body, now.Add(time.Minute), 0); err != nil {
		t.Errorf("valid signature: %v", err)
	}
	// Fixed vector, so other languages can check their implementation
	if want := "t=1800000000,v1=a65f7a3743d62642c367d54b4f2d8389baae1717a7ba8d46dcafc9596a43d29a"; header != want {
		t.Errorf("header = %s", header)
	}
	for name, err := range map[string]error{
		"other secret": VerifySignature("whsec_b", header, body, now, 0),
		"altered body": VerifySignature("whsec_a", header, append([]byte(" "), body...), now, 0),
		"too old":      VerifySignature("whsec_a", header, body, now.Add(6*time.Minute), 0),
		"from future":  VerifySignature("whsec_a", header, body, now.Add(-6*time.Minute), 0),
		"empty header": VerifySignature("whsec_a", "", body, now, 0),
		"no signature": VerifySignature("whsec_a", "t=1800000000", body, now, 0),
		"empty secret": VerifySignature("", Sign("", now, body), body, now, 0),
	} {
		if !errors.Is(err, ErrInvalidSignature) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
}

func TestChangeEventsAreFlat(t *testing.T) {
	data, err := json.Marshal(&FactCorrected{Envelope: Envelope{Type: TypeFactCorrected, EventID: "e", TenantID: "t"},
		Change: Change{PatientID: "p", Origin: "agent", RecordedBy: "key:k"}, FactID: "f2", SupersededFactID: "f1"})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]interface{}
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	if m["type"] != TypeFactCorrected || m["patient_id"] != "p" || m["recorded_by"] != "key:k" || m["superseded_fact_id"] != "f1" {
		t.Errorf("event = %s", data)
	}
}
