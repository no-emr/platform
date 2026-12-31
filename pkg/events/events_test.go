package events

import (
	"strings"
	"testing"
	"time"
)

func TestExtractionCompletedRoundTrip(t *testing.T) {
	in := &ExtractionCompleted{
		Envelope:  Envelope{Type: TypeExtractionCompleted, EventID: "e1", TenantID: "t1", OccurredAt: time.Unix(10, 0).UTC()},
		PatientID: "p1", SourceID: "s1", ClientRef: "ref", DocumentType: "lab_pdf", Status: StatusCompleted,
		FactsExtracted: 2, FactsStored: 2, FactIDs: []string{"f1", "f2"},
	}
	data, err := in.ToJSON()
	if err != nil {
		t.Fatal(err)
	}
	// IDs and counts only: no text about the record
	if strings.Contains(string(data), "summary") {
		t.Errorf("event carries a summary: %s", data)
	}
	env, err := Decode(data)
	if err != nil || env.Type != TypeExtractionCompleted || env.TenantID != "t1" {
		t.Fatalf("envelope: %+v %v", env, err)
	}
	out, err := DecodeExtractionCompleted(data)
	if err != nil || out.SourceID != "s1" || out.ClientRef != "ref" || len(out.FactIDs) != 2 || string(out.Key()) != "s1" {
		t.Fatalf("event: %+v %v", out, err)
	}
}

func TestDecodeRejectsOtherTypes(t *testing.T) {
	if _, err := Decode([]byte(`{"event_id":"x"}`)); err == nil {
		t.Error("event without type accepted")
	}
	if _, err := DecodeExtractionCompleted([]byte(`{"type":"fact.recorded"}`)); err == nil {
		t.Error("other event type decoded as extraction.completed")
	}
}
