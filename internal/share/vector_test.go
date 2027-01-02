package share

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// shareVector is a copy sealed under a published key. The browser viewer
// (internal/api/viewer/viewer.js) decrypts the same file in its own test,
// so the Go and JavaScript readers of the format cannot drift apart.
type shareVector struct {
	ShareID string `json:"share_id"`
	Key     string `json:"key"`
	Sealed  string `json:"sealed"` // base64
	RawName string `json:"expect_raw_name"`
}

const vectorPath = "testdata/share-vector.json"

func TestShareVector(t *testing.T) {
	if os.Getenv("NOEMR_WRITE_VECTOR") != "" {
		writeVector(t)
	}
	data, err := os.ReadFile(vectorPath)
	if err != nil {
		t.Fatal(err)
	}
	var v shareVector
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	sealed, _ := base64.StdEncoding.DecodeString(v.Sealed)
	c, err := OpenCopy(v.Key, v.ShareID, sealed)
	if err != nil {
		t.Fatalf("the test vector does not open: %v", err)
	}
	if c.Summary.Sections[0].Items[0].RawName != v.RawName || len(c.Documents) != 1 {
		t.Errorf("copy = %+v", c)
	}
	// Bound to its share ID
	if _, err := OpenCopy(v.Key, strings.Replace(v.ShareID, "a", "b", 1), sealed); err == nil {
		t.Error("the copy opened under another share ID")
	}
}

func writeVector(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}
	shareID := "0a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"
	plain, _ := json.Marshal(Copy{Format: "noemr-share", Version: 1,
		Summary: &Summary{PatientID: "p", Template: "general", Sections: []Section{{Key: "medications", Title: "Medications", State: StateRecorded,
			Items: []Item{{FactID: "f1", SourceID: "s1", RawName: "Metformin 500 mg (synthetic)"}}}}},
		Documents: []Document{{SourceID: "s1", MimeType: "text/plain", Content: []byte("synthetic test document")}}})
	sealed, err := sealCopy(key, shareID, plain)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := json.MarshalIndent(shareVector{ShareID: shareID, Key: base64.RawURLEncoding.EncodeToString(key),
		Sealed: base64.StdEncoding.EncodeToString(sealed), RawName: "Metformin 500 mg (synthetic)"}, "", "  ")
	if err := os.WriteFile(vectorPath, append(out, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}
