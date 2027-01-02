//go:build integration

package integration

import (
	"bytes"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestPeopleWithCLI runs the noemr binary against the API: a person starts a
// record, reads it, grants and shares it, and the CLI keeps secrets out of
// arguments and never overwrites a file
func TestPeopleWithCLI(t *testing.T) {
	e := setup(t)
	p := newPeople(t, e)
	srv := httptest.NewServer(p.server.Handler())
	defer srv.Close()

	dir := t.TempDir()
	bin := filepath.Join(dir, "noemr")
	if out, err := exec.Command("go", "build", "-o", bin, "../../cmd/noemr").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	noemr := func(token string, args ...string) (string, string, int) {
		cmd := exec.Command(bin, args...)
		cmd.Env = []string{"NOEMR_URL=" + srv.URL, "NOEMR_TOKEN=" + token}
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		return stdout.String(), stderr.String(), code
	}
	must := func(token string, args ...string) string {
		t.Helper()
		out, errOut, code := noemr(token, args...)
		if code != 0 {
			t.Fatalf("noemr %s: %d %s", strings.Join(args, " "), code, errOut)
		}
		return out
	}

	alice, bob, carol := p.token("cli-alice"), p.token("cli-bob"), p.token("cli-carol")
	out := must(alice, "start", "--born", "1980-02-03")
	m := regexp.MustCompile(`Started record (\S+) as owner`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("start = %q", out)
	}
	rec := m[1]
	if out := must(alice, "records"); !strings.Contains(out, rec) || !strings.Contains(out, "owner") {
		t.Errorf("records = %q", out)
	}
	p.json(alice, "POST", "/v1/patients/"+rec+"/facts", `{"facts":[{"fact_type":"FACT_CONDITION","raw_name":"Asthma","assertion":"present","status":"active","tags":["FACT_CONDITION"],"confidence":0.9}]}`)

	if out := must(alice, "facts", rec); !strings.Contains(out, "Asthma") || !strings.Contains(out, "condition") {
		t.Errorf("facts = %q", out)
	}
	if out := must(alice, "summary", rec); !strings.Contains(out, "Asthma") || !strings.Contains(out, "Not recorded.") {
		t.Errorf("summary = %q", out)
	}

	// A grant lets bob read; carol has none and gets the same not-found as a missing record
	bobID := strings.TrimSpace(must(bob, "me"))
	if out := must(alice, "grant", rec, bobID, "viewer", "--days", "3"); !strings.Contains(out, "as viewer") {
		t.Errorf("grant = %q", out)
	}
	if out := must(bob, "facts", rec); !strings.Contains(out, "Asthma") {
		t.Errorf("viewer facts = %q", out)
	}
	if _, errOut, code := noemr(carol, "facts", rec); code != 1 || !strings.Contains(errOut, "404") {
		t.Errorf("stranger facts = %d %q", code, errOut)
	}
	if _, errOut, code := noemr(bob, "grant", rec, bobID, "caregiver"); code != 1 {
		t.Errorf("a viewer granted access: %q", errOut)
	}
	if out := must(alice, "log", rec); !strings.Contains(out, "principal:"+bobID) {
		t.Errorf("log = %q", out)
	}

	// A share opens with its key and passcode, without sign-in
	passcode := filepath.Join(dir, "passcode")
	if err := os.WriteFile(passcode, []byte("482193\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out = must(alice, "share", "--passcode-file", passcode, rec)
	sm := regexp.MustCompile(`Share (\S+),`).FindStringSubmatch(out)
	km := regexp.MustCompile(`Link \(shown once; the key after # is not stored\): http\S+/s/\S+#(\S+)`).FindStringSubmatch(out)
	if sm == nil || km == nil {
		t.Fatalf("share = %q", out)
	}
	if out := must("", "open", "--passcode-file", passcode, "--viewer", "Dr Test", sm[1], km[1]); !strings.Contains(out, "Asthma") {
		t.Errorf("open = %q", out)
	}
	if _, errOut, code := noemr("", "open", "--passcode-file", passcode, sm[1], strings.Repeat("A", len(km[1]))); code != 1 || !strings.Contains(errOut, "key does not open") {
		t.Errorf("wrong key = %d %q", code, errOut)
	}
	if out := must(alice, "shares", rec); !strings.Contains(out, sm[1]) || !strings.Contains(out, "active") {
		t.Errorf("shares = %q", out)
	}

	// Export writes a private file and never overwrites one
	archive := filepath.Join(dir, "record.zip")
	must(alice, "export", rec, archive)
	if st, err := os.Stat(archive); err != nil || st.Mode().Perm() != 0o600 || st.Size() == 0 {
		t.Errorf("archive = %v %v", st, err)
	}
	if _, _, code := noemr(alice, "export", rec, archive); code != 1 {
		t.Error("export overwrote a file")
	}

	// Destructive commands need --yes; usage errors exit 2
	if _, errOut, code := noemr(alice, "delete", rec); code != 1 || !strings.Contains(errOut, "--yes") {
		t.Errorf("delete without --yes = %d %q", code, errOut)
	}
	if _, errOut, code := noemr(alice, "facts"); code != 2 || !strings.Contains(errOut, "usage: noemr facts") {
		t.Errorf("usage = %d %q", code, errOut)
	}
}
