package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClaudeGenerate_SendsSystemMediaAndFallback(t *testing.T) {
	var body map[string]interface{}
	var beta string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		beta = r.Header.Get("anthropic-beta")
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-5",
			"content":[{"type":"text","text":"{\"facts\":[]}"}],"stop_reason":"end_turn",
			"usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":90,"cache_creation_input_tokens":0}}`))
	}))
	defer srv.Close()

	p, err := NewClaudeProvider(ClaudeConfig{APIKey: "k", BaseURL: srv.URL, MaxTokens: 100})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := p.Generate(context.Background(), &GenerateRequest{
		SystemPrompt: "extract",
		MessageText:  "read this",
		Media:        []Media{{Data: []byte("png"), MimeType: "image/png"}, {Data: []byte("%PDF"), MimeType: "application/pdf"}},
		JSONOutput:   true,
	})
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if resp.Text != `{"facts":[]}` || resp.InputTokens != 100 || resp.OutputTokens != 5 {
		t.Errorf("resp = %+v", resp)
	}
	if !strings.Contains(beta, serverSideFallbackBeta) || body["fallbacks"] != "default" {
		t.Errorf("fallback not requested: beta=%q fallbacks=%v", beta, body["fallbacks"])
	}
	if _, ok := body["temperature"]; ok {
		t.Error("temperature must not be sent")
	}
	msgs := body["messages"].([]interface{})
	if len(msgs) != 1 {
		t.Fatalf("messages = %d", len(msgs))
	}
	last := msgs[0].(map[string]interface{})["content"].([]interface{})
	types := []string{}
	for _, b := range last {
		types = append(types, b.(map[string]interface{})["type"].(string))
	}
	if strings.Join(types, ",") != "image,document,text" {
		t.Errorf("content types = %v", types)
	}
}

func TestClaudeGenerate_Refusal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"m","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],
			"stop_reason":"refusal","stop_details":{"type":"refusal","category":"bio"},"usage":{"input_tokens":1,"output_tokens":0}}`))
	}))
	defer srv.Close()
	p, _ := NewClaudeProvider(ClaudeConfig{APIKey: "k", BaseURL: srv.URL})
	if _, err := p.Generate(context.Background(), &GenerateRequest{MessageText: "x"}); err == nil {
		t.Error("refusal should be an error")
	}
}

func TestBuildClaudeContent_RejectsUnsupportedMedia(t *testing.T) {
	if _, err := buildClaudeContent(&GenerateRequest{Media: []Media{{MimeType: "audio/ogg", Data: []byte("x")}}}); err == nil {
		t.Error("audio should be rejected")
	}
	if _, err := buildClaudeContent(&GenerateRequest{}); err == nil {
		t.Error("empty request should be rejected")
	}
}
