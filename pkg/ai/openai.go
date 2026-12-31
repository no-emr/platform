package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/no-emr/platform/pkg/logger"
)

// OpenAIProvider speaks the Chat Completions API that OpenAI and many other
// servers offer (Azure OpenAI, Ollama, vLLM, LM Studio and hosted gateways),
// over plain HTTP. Whether a server accepts images or PDFs depends on it and
// its model; an input it refuses is a provider error, never a silent skip.
type OpenAIProvider struct {
	http      *http.Client
	baseURL   string
	apiKey    string
	model     string
	maxTokens int
	timeout   time.Duration
}

// OpenAIConfig configures an OpenAI-compatible provider
type OpenAIConfig struct {
	// BaseURL is the API root, ending before /chat/completions (default https://api.openai.com/v1)
	BaseURL string
	// APIKey is sent as a bearer token; local servers may need none
	APIKey    string
	Model     string
	MaxTokens int
	Timeout   time.Duration
}

// NewOpenAIProvider creates an OpenAI-compatible provider
func NewOpenAIProvider(cfg OpenAIConfig) (*OpenAIProvider, error) {
	if cfg.Model == "" {
		return nil, fmt.Errorf("openai model is required (OPENAI_MODEL)")
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://api.openai.com/v1"
	}
	if cfg.MaxTokens == 0 {
		cfg.MaxTokens = 1024
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 60 * time.Second
	}
	return &OpenAIProvider{http: &http.Client{}, baseURL: strings.TrimRight(cfg.BaseURL, "/"), apiKey: cfg.APIKey,
		model: cfg.Model, maxTokens: cfg.MaxTokens, timeout: cfg.Timeout}, nil
}

type chatRequest struct {
	Model               string          `json:"model"`
	Messages            []chatMessage   `json:"messages"`
	MaxCompletionTokens int             `json:"max_completion_tokens"`
	ResponseFormat      *responseFormat `json:"response_format,omitempty"`
}

type chatMessage struct {
	Role    string      `json:"role"`
	Content interface{} `json:"content"` // a string, or content parts
}

type responseFormat struct {
	Type string `json:"type"`
}

type chatResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Message      struct {
			Content *string `json:"content"`
			Refusal *string `json:"refusal"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

// Generate sends one chat completion. Temperature is not sent: reasoning
// models reject it, and extraction does not depend on it.
func (o *OpenAIProvider) Generate(ctx context.Context, req *GenerateRequest) (*GenerateResponse, error) {
	start := time.Now()
	content, err := openAIContent(req)
	if err != nil {
		return nil, NewProviderError("openai", err, "unsupported input")
	}
	maxTokens := o.maxTokens
	if req.MaxTokens > 0 {
		maxTokens = req.MaxTokens
	}
	body := chatRequest{Model: o.model, MaxCompletionTokens: maxTokens}
	if req.SystemPrompt != "" {
		body.Messages = append(body.Messages, chatMessage{Role: "system", Content: req.SystemPrompt})
	}
	body.Messages = append(body.Messages, chatMessage{Role: "user", Content: content})
	if req.JSONOutput {
		body.ResponseFormat = &responseFormat{Type: "json_object"}
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, NewProviderError("openai", err, "encode request")
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, o.timeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(timeoutCtx, http.MethodPost, o.baseURL+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return nil, NewProviderError("openai", err, "build request")
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if o.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+o.apiKey)
	}
	resp, err := o.http.Do(httpReq)
	if err != nil {
		// The error names the URL only; it carries no request content
		return nil, NewProviderError("openai", fmt.Errorf("request failed"), "failed to generate response")
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, NewProviderError("openai", err, "read response")
	}
	if resp.StatusCode != http.StatusOK {
		// The body may echo the input: log the status only
		logger.ErrorCtx(ctx, "openai api error", zap.Int("status_code", resp.StatusCode), zap.String("model", o.model))
		return nil, NewProviderError("openai", fmt.Errorf("status %d", resp.StatusCode), "failed to generate response")
	}
	var out chatResponse
	if err := json.Unmarshal(raw, &out); err != nil || len(out.Choices) == 0 {
		return nil, NewProviderError("openai", fmt.Errorf("no choices in response"), "unusable response")
	}
	choice := out.Choices[0]
	if choice.Message.Refusal != nil && *choice.Message.Refusal != "" {
		return nil, NewProviderError("openai", fmt.Errorf("refusal"), "request declined by the model")
	}
	text := ""
	if choice.Message.Content != nil {
		text = *choice.Message.Content
	}
	truncated := choice.FinishReason == "length"
	if truncated {
		logger.WarnCtx(ctx, "openai response hit max tokens", zap.Int("max_tokens", maxTokens))
	}
	model := out.Model
	if model == "" {
		model = o.model
	}
	response := &GenerateResponse{
		Text: text, Truncated: truncated,
		InputTokens: out.Usage.PromptTokens, OutputTokens: out.Usage.CompletionTokens,
		TotalTokens: out.Usage.PromptTokens + out.Usage.CompletionTokens,
		Model:       model, Duration: time.Since(start), Provider: "openai",
	}
	logger.InfoCtx(ctx, "openai response generated", zap.String("model", model),
		zap.Int("input_tokens", response.InputTokens), zap.Int("output_tokens", response.OutputTokens), zap.Duration("duration", response.Duration))
	return response, nil
}

// openAIContent converts text and media into content parts; media first
func openAIContent(req *GenerateRequest) ([]map[string]interface{}, error) {
	parts := make([]map[string]interface{}, 0, len(req.Media)+1)
	for _, m := range req.Media {
		mime := strings.ToLower(m.MimeType)
		data := base64.StdEncoding.EncodeToString(m.Data)
		switch {
		case mime == "image/jpeg" || mime == "image/png" || mime == "image/gif" || mime == "image/webp":
			parts = append(parts, map[string]interface{}{"type": "image_url",
				"image_url": map[string]string{"url": "data:" + mime + ";base64," + data}})
		case mime == "application/pdf":
			parts = append(parts, map[string]interface{}{"type": "file",
				"file": map[string]string{"filename": "document.pdf", "file_data": "data:application/pdf;base64," + data}})
		case strings.HasPrefix(mime, "text/") || mime == "application/json" || mime == "application/fhir+json":
			parts = append(parts, map[string]interface{}{"type": "text", "text": string(m.Data)})
		default:
			return nil, fmt.Errorf("openai-compatible input %s is not supported", m.MimeType)
		}
	}
	if strings.TrimSpace(req.MessageText) != "" {
		parts = append(parts, map[string]interface{}{"type": "text", "text": req.MessageText})
	}
	if len(parts) == 0 {
		return nil, fmt.Errorf("empty request")
	}
	return parts, nil
}

// Name returns the provider name
func (o *OpenAIProvider) Name() string { return "openai" }

// HealthCheck asks the server for its model list; servers that do not offer
// it are checked by their first request instead
func (o *OpenAIProvider) HealthCheck(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.baseURL+"/models", nil)
	if err != nil {
		return NewProviderError("openai", err, "health check failed")
	}
	if o.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+o.apiKey)
	}
	resp, err := o.http.Do(req)
	if err != nil {
		return NewProviderError("openai", fmt.Errorf("request failed"), "health check failed")
	}
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return NewProviderError("openai", fmt.Errorf("status %d", resp.StatusCode), "health check failed")
	}
	return nil
}
