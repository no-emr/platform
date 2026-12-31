package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type openAPIParam struct {
	Name string `json:"name"`
	In   string `json:"in"`
}

type openAPIOp struct {
	OperationID string             `json:"operationId"`
	Summary     string             `json:"summary"`
	Parameters  []openAPIParam     `json:"parameters"`
	Security    []map[string][]any `json:"security"`
	Scopes      *[]string          `json:"x-noemr-scopes"`
	Responses   map[string]any     `json:"responses"`
}

func loadOpenAPI(t *testing.T) map[string]map[string]openAPIOp {
	t.Helper()
	data, err := os.ReadFile("../../docs/api/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]openAPIOp `json:"paths"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("openapi.json: %v", err)
	}
	return doc.Paths
}

var ginParam = regexp.MustCompile(`:([a-z_]+)`)

// TestOpenAPIMatchesRoutes fails when a route is added, removed or renamed
// without the same change to docs/api/openapi.json
func TestOpenAPIMatchesRoutes(t *testing.T) {
	spec := loadOpenAPI(t)
	documented := map[string]bool{}
	for path, ops := range spec {
		for method, op := range ops {
			documented[strings.ToUpper(method)+" "+path] = true
			if op.OperationID == "" || op.Summary == "" || len(op.Responses) == 0 {
				t.Errorf("%s %s: operationId, summary and responses are required", method, path)
			}
		}
	}
	served := map[string]bool{}
	for _, r := range newEnv(t).server.Handler().(*gin.Engine).Routes() {
		served[r.Method+" "+ginParam.ReplaceAllString(r.Path, "{$1}")] = true
	}
	var missing, extra []string
	for k := range served {
		if !documented[k] {
			missing = append(missing, k)
		}
	}
	for k := range documented {
		if !served[k] {
			extra = append(extra, k)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if len(missing) > 0 || len(extra) > 0 {
		t.Errorf("openapi.json is out of date\nserved but not documented: %v\ndocumented but not served: %v", missing, extra)
	}
}

// TestOpenAPIScopesAndParameters checks each operation's documented scopes
// against what the server enforces, and that every documented query
// parameter is accepted
func TestOpenAPIScopesAndParameters(t *testing.T) {
	e := newEnv(t)
	e.server.deps.Records = &fakeRecords{}
	h := e.server.Handler()
	fill := strings.NewReplacer("{patient_id}", patientID, "{tenant_id}", "t1",
		"{source_id}", "33333333-3333-3333-3333-333333333333", "{fact_id}", "33333333-3333-3333-3333-333333333333",
		"{link_id}", "33333333-3333-3333-3333-333333333333", "{key_id}", "k1", "{webhook_id}", "w1")
	for path, ops := range loadOpenAPI(t) {
		for method, op := range ops {
			method = strings.ToUpper(method)
			url := fill.Replace(path)
			if op.Scopes == nil && len(op.Security) == 1 && op.Security[0]["signIn"] != nil {
				// For signed-in principals only: no key scope opens it
				for _, scope := range []string{"ingest", "read", "write", "clinician"} {
					if w := serve(h, method, url, "only-"+scope); w.Code != http.StatusForbidden {
						t.Errorf("%s %s with %s key = %d, want 403", method, path, scope, w.Code)
					}
				}
				continue
			}
			if op.Scopes == nil {
				if len(op.Security) > 0 && path != "/health" {
					if w := serve(h, method, url, "nmr_unknown"); w.Code != http.StatusUnauthorized {
						t.Errorf("%s %s with a system key = %d, want 401", method, path, w.Code)
					}
				}
				continue
			}
			for _, scope := range []string{"ingest", "read", "write", "clinician"} {
				w := serve(h, method, url, "only-"+scope)
				allowed := len(*op.Scopes) == 0 || slices.Contains(*op.Scopes, scope)
				if allowed == (w.Code == http.StatusForbidden) {
					t.Errorf("%s %s with %s key = %d; documented scopes %v", method, path, scope, w.Code, *op.Scopes)
				}
			}
			if method != http.MethodGet {
				continue
			}
			key := "only-read"
			if len(*op.Scopes) > 0 {
				key = "only-" + (*op.Scopes)[0]
			}
			for _, p := range op.Parameters {
				if p.In != "query" {
					continue
				}
				w := serve(h, method, url+"?"+p.Name+"=1", key)
				if strings.Contains(w.Body.String(), "unknown query parameter") {
					t.Errorf("%s %s refuses documented parameter %s", method, path, p.Name)
				}
			}
			if w := serve(h, method, url+"?no_such_parameter=1", key); strings.HasPrefix(path, "/v1/patients/") && w.Code != http.StatusBadRequest {
				t.Errorf("%s %s accepts an undocumented parameter: %d", method, path, w.Code)
			}
		}
	}
}

func serve(h http.Handler, method, url, key string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, url, nil)
	req.Header.Set("Authorization", "Bearer "+key)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}
