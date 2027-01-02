package api

import (
	"net/http"
	"strings"
	"testing"
)

func TestViewerPage(t *testing.T) {
	h := newEnv(t).server.Handler()
	w := serve(h, "GET", "/s/0a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `<script src="/viewer/viewer.js"`) {
		t.Fatalf("page = %d %s", w.Code, w.Body)
	}
	for k, want := range map[string]string{
		"Content-Security-Policy": "default-src 'none'; script-src 'self'",
		"Referrer-Policy":         "no-referrer",
		"Cache-Control":           "no-store",
		"X-Frame-Options":         "DENY",
		"Content-Type":            "text/html",
	} {
		if got := w.Header().Get(k); !strings.Contains(got, want) {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	// No inline script: the policy would refuse it
	if strings.Contains(w.Body.String(), "<script>") || strings.Contains(w.Body.String(), "style=") {
		t.Error("the page has inline script or style")
	}
	if w := serve(h, "GET", "/s/not-a-share", ""); w.Code != http.StatusNotFound {
		t.Errorf("bad share ID = %d", w.Code)
	}
	for file, ctype := range map[string]string{"viewer.js": "text/javascript", "viewer.css": "text/css"} {
		if w := serve(h, "GET", "/viewer/"+file, ""); w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), ctype) {
			t.Errorf("%s = %d %s", file, w.Code, w.Header().Get("Content-Type"))
		}
	}
	for _, bad := range []string{"/viewer/index.html", "/viewer/..%2Fviewer.go", "/viewer/viewer.test.mjs"} {
		if w := serve(h, "GET", bad, ""); w.Code != http.StatusNotFound {
			t.Errorf("%s = %d", bad, w.Code)
		}
	}
}
