package share

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"testing"
)

func TestCopyEncryption(t *testing.T) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	plain, _ := json.Marshal(Copy{Format: "noemr-share", Version: 1, Summary: &Summary{PatientID: "p1"}})
	sealed, err := sealCopy(key, "share-1", plain)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("p1")) {
		t.Fatal("copy is readable without the key")
	}
	k := base64.RawURLEncoding.EncodeToString(key)
	c, err := OpenCopy(k, "share-1", sealed)
	if err != nil || c.Summary.PatientID != "p1" {
		t.Fatalf("open = %+v %v", c, err)
	}
	// Bound to its share: the same bytes under another share ID do not open
	if _, err := OpenCopy(k, "share-2", sealed); err == nil {
		t.Error("copy opened under another share ID")
	}
	other := make([]byte, 32)
	if _, err := rand.Read(other); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenCopy(base64.RawURLEncoding.EncodeToString(other), "share-1", sealed); err == nil {
		t.Error("copy opened with another key")
	}
}

func TestPasscodeHash(t *testing.T) {
	h, err := hashPasscode("483920")
	if err != nil {
		t.Fatal(err)
	}
	if !checkPasscode(h, "483920") || checkPasscode(h, "483921") || checkPasscode(h, "") {
		t.Error("passcode check is wrong")
	}
	h2, _ := hashPasscode("483920")
	if h == h2 {
		t.Error("hashes are not salted")
	}
	for _, bad := range []string{"", "md5$1$x$y", "pbkdf2-sha256$0$AA$AA", "pbkdf2-sha256$99999999999$AA$AA"} {
		if checkPasscode(bad, "483920") {
			t.Errorf("malformed hash %q accepted", bad)
		}
	}
}
