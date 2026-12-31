package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOpenAIGenerate(t *testing.T) {
	var got map[string]interface{}
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %s", r.URL.Path)
		}
		auth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got)
		_, _ = w.Write([]byte(`{"model":"m-2026","choices":[{"finish_reason":"stop","message":{"content":"{\"facts\":[]}"}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`))
	}))
	defer srv.Close()
	p, err := NewOpenAIProvider(OpenAIConfig{BaseURL: srv.URL + "/v1/", APIKey: "k", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := p.Generate(context.Background(), &GenerateRequest{SystemPrompt: "sys", MessageText: "read this", JSONOutput: true, MaxTokens: 99,
		Media: []Media{{Data: []byte{1, 2}, MimeType: "image/png"}, {Data: []byte("%PDF"), MimeType: "application/pdf"}}})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Text != `{"facts":[]}` || resp.Model != "m-2026" || resp.TotalTokens != 15 || resp.Truncated || resp.Provider != "openai" {
		t.Errorf("resp = %+v", resp)
	}
	if auth != "Bearer k" {
		t.Errorf("auth = %q", auth)
	}
	body, _ := json.Marshal(got)
	for _, want := range []string{`"model":"m"`, `"max_completion_tokens":99`, `"response_format":{"type":"json_object"}`,
		`{"content":"sys","role":"system"}`, `"url":"data:image/png;base64,AQI="`, `"file_data":"data:application/pdf;base64,JVBERg=="`, `"text":"read this"`} {
		if !strings.Contains(string(body), want) {
			t.Errorf("request lacks %s: %s", want, body)
		}
	}
	if strings.Contains(string(body), "temperature") {
		t.Error("temperature sent")
	}
}

func TestOpenAIErrors(t *testing.T) {
	cases := map[string]struct {
		status int
		body   string
		want   string
		trunc  bool
	}{
		"status":    {500, `{"error":{"message":"echo of the input"}}`, "status 500", false},
		"refusal":   {200, `{"choices":[{"message":{"content":null,"refusal":"no"}}]}`, "declined", false},
		"no choice": {200, `{"choices":[]}`, "unusable", false},
		"length":    {200, `{"choices":[{"finish_reason":"length","message":{"content":"{"}}]}`, "", true},
	}
	for name, c := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(c.status)
			_, _ = w.Write([]byte(c.body))
		}))
		p, _ := NewOpenAIProvider(OpenAIConfig{BaseURL: srv.URL, Model: "m"})
		resp, err := p.Generate(context.Background(), &GenerateRequest{MessageText: "x"})
		srv.Close()
		if c.want == "" {
			if err != nil || !resp.Truncated {
				t.Errorf("%s: %+v %v", name, resp, err)
			}
			continue
		}
		full := ""
		if err != nil {
			full = err.Error() + " " + errors.Unwrap(err).Error()
		}
		if err == nil || !strings.Contains(full, c.want) || strings.Contains(full, "echo") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	p, _ := NewOpenAIProvider(OpenAIConfig{Model: "m"})
	if _, err := p.Generate(context.Background(), &GenerateRequest{Media: []Media{{MimeType: "audio/ogg"}}}); err == nil {
		t.Error("audio accepted")
	}
}
