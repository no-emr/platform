//go:build integration

package integration

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// TestExportFHIR: the FHIR view carries the current version of each fact, as
// worded, is a logged read, and is refused to anyone without a grant
func TestExportFHIR(t *testing.T) {
	e := setup(t)
	p := newPeople(t, e)
	alice, bob, carol := p.token("fhir-alice"), p.token("fhir-bob"), p.token("fhir-carol")
	patientID, _, _ := fillRecord(t, p, alice, bob)
	base := "/v1/patients/" + patientID

	w := p.do(alice, "GET", base+"/fhir", "", nil)
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/fhir+json" || w.Header().Get("NoEMR-Facts-Not-Carried") == "" {
		t.Fatalf("fhir = %d %v %s", w.Code, w.Header(), w.Body)
	}
	var bundle struct {
		ResourceType string `json:"resourceType"`
		Type         string `json:"type"`
		Entry        []struct {
			Resource map[string]interface{} `json:"resource"`
		} `json:"entry"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &bundle); err != nil || bundle.ResourceType != "Bundle" || bundle.Type != "collection" {
		t.Fatalf("bundle = %+v %v", bundle, err)
	}
	kinds := map[string]int{}
	for _, en := range bundle.Entry {
		kinds[en.Resource["resourceType"].(string)]++
	}
	if kinds["Patient"] != 1 || kinds["AllergyIntolerance"] != 1 || kinds["MedicationStatement"] != 1 {
		t.Errorf("resources = %v", kinds)
	}
	body := w.Body.String()
	// The correction replaced the dose; the superseded version is not current
	if !strings.Contains(body, `"text":"Penicillin"`) || !strings.Contains(body, `"value":850`) || strings.Contains(body, `"value":500`) {
		t.Errorf("fhir body = %s", body)
	}

	for name, tok := range map[string]string{"ex-viewer": bob, "stranger": carol} {
		if w := p.do(tok, "GET", base+"/fhir", "", nil); w.Code != http.StatusNotFound {
			t.Errorf("%s fhir = %d", name, w.Code)
		}
	}
	if log := p.do(alice, "GET", base+"/access-log", "", nil).Body.String(); !strings.Contains(log, `"resource":"GET /v1/patients/{patient_id}/fhir"`) {
		t.Errorf("access log = %s", log)
	}
}
