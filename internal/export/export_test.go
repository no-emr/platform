package export

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

func TestPassphrase(t *testing.T) {
	archive := []byte("PK fake archive")
	locked, err := Lock(archive, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !Locked(locked) || bytes.Contains(locked, archive) {
		t.Fatal("locked archive is readable")
	}
	got, err := Unlock(locked, "correct horse battery")
	if err != nil || !bytes.Equal(got, archive) {
		t.Fatalf("unlock = %q %v", got, err)
	}
	if _, err := Unlock(locked, "wrong horse battery"); !errors.Is(err, ErrPassphrase) {
		t.Errorf("wrong passphrase = %v", err)
	}
	tampered := bytes.Clone(locked)
	tampered[len(magic)+17] ^= 1 // iterations are authenticated
	if _, err := Unlock(tampered, "correct horse battery"); err == nil {
		t.Error("tampered header accepted")
	}
	if _, err := Lock(archive, "short"); err == nil {
		t.Error("short passphrase accepted")
	}
	if Locked(archive) {
		t.Error("a plain archive reads as locked")
	}
}

func testArchive(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	m := Manifest{Format: Format, FormatVersion: FormatVersion, ExportedAt: time.Unix(0, 0).UTC(),
		Tables: map[string]string{"facts.jsonl": "patient_fact"}, Files: map[string]File{}}
	out, err := writeZip(files, m)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRead(t *testing.T) {
	good := testArchive(t, map[string][]byte{
		"facts.jsonl":  []byte(`{"fact_id":"f1","confidence":0.90,"raw_name":"x"}` + "\n"),
		"documents/s1": []byte("original"),
		"summary.html": []byte("<html></html>"),
	})
	c, err := Read(good, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Rows["patient_fact"]) != 1 || string(c.Documents["documents/s1"]) != "original" {
		t.Fatalf("contents = %+v", c)
	}
	// Numbers are kept as written, so a round trip changes nothing
	if n := c.Rows["patient_fact"][0]["confidence"]; n == nil || n.(interface{ String() string }).String() != "0.90" {
		t.Errorf("confidence = %v", n)
	}

	if _, err := Read(good, 10); err == nil {
		t.Error("archive over the size limit accepted")
	}
	if _, err := Read([]byte("not a zip"), 1<<20); err == nil {
		t.Error("non-zip accepted")
	}

	// A file changed after export, or one the manifest does not list, is refused
	var buf bytes.Buffer
	zr, _ := zip.NewReader(bytes.NewReader(good), int64(len(good)))
	zw := zip.NewWriter(&buf)
	write := func(name string, content []byte) {
		t.Helper()
		w, err := zw.Create(name)
		if err == nil {
			_, err = w.Write(content)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(f.Name, "documents/s1") {
			content = []byte("altered!")
		}
		write(f.Name, content)
	}
	write("noemr-export/extra.txt", []byte("x"))
	_ = zw.Close()
	if _, err := Read(buf.Bytes(), 1<<20); err == nil {
		t.Error("altered archive accepted")
	}

	buf.Reset()
	zw = zip.NewWriter(&buf)
	write("../escape", []byte("x"))
	_ = zw.Close()
	if _, err := Read(buf.Bytes(), 1<<20); err == nil {
		t.Error("file outside noemr-export/ accepted")
	}
}

func TestExcludedAndExportedDoNotOverlap(t *testing.T) {
	for _, name := range Tables() {
		if _, ok := Excluded[name]; ok {
			t.Errorf("%s is both exported and excluded", name)
		}
	}
}

func TestSectionTitle(t *testing.T) {
	for in, want := range map[string]string{"FACT_LAB_RESULT": "Lab result", "FACT_ALLERGY": "Allergy", "": ""} {
		if got := sectionTitle(in); got != want {
			t.Errorf("sectionTitle(%q) = %q", in, got)
		}
	}
}
