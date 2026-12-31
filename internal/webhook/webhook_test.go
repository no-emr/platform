package webhook

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/no-emr/platform/pkg/events"
)

func TestValidateURL(t *testing.T) {
	for _, c := range []struct {
		url          string
		allowPrivate bool
		ok           bool
	}{
		{"https://example.org/hooks?x=1", false, true},
		{"http://example.org/", false, false},
		{"http://localhost:9000/", true, true},
		{"ftp://example.org/", true, false},
		{"https://user:pw@example.org/", false, false},
		{"https://example.org/#f", false, false},
		{"https://127.0.0.1/", false, false},
		{"https://[::ffff:10.0.0.1]/", false, false},
		{"/relative", false, false},
		{"", false, false},
	} {
		if err := validateURL(c.url, c.allowPrivate); (err == nil) != c.ok {
			t.Errorf("validateURL(%q, %v) = %v", c.url, c.allowPrivate, err)
		}
	}
}

func TestPublicAddr(t *testing.T) {
	for addr, want := range map[string]bool{
		"93.184.216.34": true, "2606:4700::1111": true,
		"127.0.0.1": false, "10.1.2.3": false, "172.16.0.1": false, "192.168.1.1": false, "169.254.169.254": false,
		"100.64.0.1": false, "0.0.0.0": false, "224.0.0.1": false, "255.255.255.255": false,
		"::1": false, "fe80::1": false, "fd00::1": false, "::ffff:169.254.169.254": false, "64:ff9b::a9fe:a9fe": false, "2002:7f00:1::": false,
	} {
		if got := publicAddr(netip.MustParseAddr(addr)); got != want {
			t.Errorf("publicAddr(%s) = %v", addr, got)
		}
	}
}

// plainSealer returns values unchanged
type plainSealer struct{}

func (plainSealer) Seal(_ context.Context, _, _, _ string, b []byte) ([]byte, error) { return b, nil }
func (plainSealer) Open(_ context.Context, _, _, _ string, b []byte) ([]byte, error) { return b, nil }

func TestSend(t *testing.T) {
	var verified error
	status := 200
	redirected := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/elsewhere" {
			redirected = true
			return
		}
		if r.URL.Path == "/slow" {
			time.Sleep(300 * time.Millisecond)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		verified = events.VerifySignature("whsec_s", r.Header.Get(events.HeaderSignature), body, time.Now(), 0)
		if status == http.StatusFound {
			w.Header().Set("Location", "/elsewhere")
		}
		w.WriteHeader(status)
	}))
	defer srv.Close()
	d := &Deliverer{store: &Store{sealer: plainSealer{}}, client: newClient(200*time.Millisecond, true)}
	item := delivery{url: srv.URL, eventID: "e1", eventType: "facts.recorded", payloadEnc: []byte(`{"a":1}`), secretEnc: []byte("whsec_s")}
	ctx := context.Background()

	if got := d.send(ctx, item); got != "" || verified != nil {
		t.Errorf("delivery = %q, signature %v", got, verified)
	}
	status = 500
	if got := d.send(ctx, item); got != "http_500" {
		t.Errorf("500 = %q", got)
	}
	status = http.StatusFound
	if got := d.send(ctx, item); got != "http_302" || redirected {
		t.Errorf("redirect = %q, followed %v", got, redirected)
	}
	slow := item
	slow.url += "/slow"
	if got := d.send(ctx, slow); got != "timeout" {
		t.Errorf("slow = %q", got)
	}

	// A name that resolves to a private address is refused at connection time
	d.client = newClient(time.Second, false)
	item.url = strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	if got := d.send(ctx, item); got != "blocked_address" {
		t.Errorf("private address = %q", got)
	}
}
