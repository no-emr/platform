package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/no-emr/platform/internal/access"
)

// TestTokensVerify: the platform's own verifier, with discovery, accepts what this issuer signs
func TestTokensVerify(t *testing.T) {
	srv := httptest.NewUnstartedServer(nil)
	srv.Start()
	defer srv.Close()
	h, err := newHandler(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	srv.Config.Handler = h

	ctx := context.Background()
	v, err := access.NewVerifier(ctx, []access.Issuer{{URL: srv.URL, Audience: Audience}})
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string) (int, string) {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, strings.TrimSpace(string(b))
	}
	code, tok := get("/token?name=alice")
	if code != 200 {
		t.Fatalf("token = %d %s", code, tok)
	}
	id, err := v.Verify(ctx, tok)
	if err != nil || id.Subject != "alice" || id.Issuer != srv.URL || time.Since(id.AuthenticatedAt) > time.Minute {
		t.Errorf("verify = %+v %v", id, err)
	}
	for _, bad := range []string{"", "Alice", "a b", "../x"} {
		if code, _ := get("/token?name=" + bad); code != http.StatusBadRequest {
			t.Errorf("name %q = %d", bad, code)
		}
	}
}

func TestRefusesOutsideLocal(t *testing.T) {
	t.Setenv("ENVIRONMENT", "production")
	if err := run(); err == nil || !strings.Contains(err.Error(), "ENVIRONMENT=local") {
		t.Errorf("run = %v", err)
	}
}
