package events

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

// webhookVector is a delivery signed under a published secret. The Python and
// TypeScript SDKs (sdk/) verify the same file in their tests, so the three
// verifiers cannot drift apart.
type webhookVector struct {
	Secret    string `json:"secret"`
	Timestamp int64  `json:"timestamp"`
	Body      string `json:"body"`
	Header    string `json:"header"`
}

const webhookVectorPath = "testdata/webhook-vector.json"

func TestWebhookVector(t *testing.T) {
	if os.Getenv("NOEMR_WRITE_VECTOR") != "" {
		body := `{"type":"extraction.completed","event_id":"7d7c1c3e-4a7e-4a8f-9c1e-3f0b8d2a6c11","tenant_id":"00000000-0000-4000-8000-000000000001","occurred_at":"2026-01-01T00:00:00Z","patient_id":"00000000-0000-4000-8000-000000000002","source_id":"00000000-0000-4000-8000-000000000003","status":"completed","facts_stored":2}`
		at := time.Unix(1767225600, 0)
		v := webhookVector{Secret: "whsec_test_vector_not_a_real_secret", Timestamp: at.Unix(), Body: body}
		v.Header = Sign(v.Secret, at, []byte(body))
		data, _ := json.MarshalIndent(v, "", "  ")
		if err := os.WriteFile(webhookVectorPath, append(data, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(webhookVectorPath)
	if err != nil {
		t.Fatal(err)
	}
	var v webhookVector
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	at := time.Unix(v.Timestamp, 0)
	if err := VerifySignature(v.Secret, v.Header, []byte(v.Body), at.Add(time.Minute), 0); err != nil {
		t.Fatalf("the vector does not verify: %v", err)
	}
	if VerifySignature(v.Secret, v.Header, []byte(v.Body+" "), at, 0) == nil {
		t.Error("an altered body verified")
	}
	if VerifySignature(v.Secret, v.Header, []byte(v.Body), at.Add(6*time.Minute), 0) == nil {
		t.Error("an old delivery verified")
	}
}
