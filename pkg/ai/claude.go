package ai

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
	"go.uber.org/zap"

	"github.com/no-emr/platform/pkg/logger"
)

// DefaultClaudeModel is used when CLAUDE_MODEL is not set
const DefaultClaudeModel = "claude-opus-5-5"

// serverSideFallbackBeta lets the API re-serve a safety-classifier refusal on
// another model inside the same call ("fallbacks": "default")
const serverSideFallbackBeta = "server-side-fallback-2026-07-01"

// ClaudeProvider implements the Provider interface with the Anthropic Messages API
type ClaudeProvider struct {
	client       anthropic.Client
	model        string
	maxTokens    int
	timeout      time.Duration
	systemPrompt string
}

// ClaudeConfig holds Claude-specific configuration
type ClaudeConfig struct {
	APIKey       string
	Model        string
	MaxTokens    int
	Timeout      time.Duration
	SystemPrompt string
	// BaseURL overrides the API endpoint (tests, proxies); empty uses the default
	BaseURL string
}

// NewClaudeProvider creates a Claude provider
func NewClaudeProvider(cfg ClaudeConfig) (*ClaudeProvider, error) {
	if cfg.APIKey == "" {
		return nil, fmt.Errorf("claude api key is required")
	}
	if cfg.Model == "" {
		cfg.Model = DefaultClaudeModel
	}
	if cfg.MaxTokens == 0 {
		cfg.MaxTokens = 1024
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 60 * time.Second
	}

	opts := []option.RequestOption{option.WithAPIKey(cfg.APIKey)}
	if cfg.BaseURL != "" {
		opts = append(opts, option.WithBaseURL(cfg.BaseURL))
	}
	return &ClaudeProvider{
		client:       anthropic.NewClient(opts...),
		model:        cfg.Model,
		maxTokens:    cfg.MaxTokens,
		timeout:      cfg.Timeout,
		systemPrompt: cfg.SystemPrompt,
	}, nil
}

// Generate sends one Messages API request. Temperature is not sent: current
// Claude models reject sampling parameters.
func (c *ClaudeProvider) Generate(ctx context.Context, req *GenerateRequest) (*GenerateResponse, error) {
	startTime := time.Now()

	content, err := buildClaudeContent(req)
	if err != nil {
		return nil, NewProviderError("claude", err, "unsupported input")
	}

	maxTokens := c.maxTokens
	if req.MaxTokens > 0 {
		maxTokens = req.MaxTokens
	}

	params := anthropic.MessageNewParams{
		Model:     anthropic.Model(c.model),
		MaxTokens: int64(maxTokens),
		Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(content...)},
	}
	system := req.SystemPrompt
	if system == "" {
		system = c.systemPrompt
	}
	if system != "" {
		// The extraction instructions are large and stable per source type: cache them
		params.System = []anthropic.TextBlockParam{{
			Text:         system,
			CacheControl: anthropic.NewCacheControlEphemeralParam(),
		}}
	}
	if req.JSONOutput || req.LowEffort {
		// Short structured outputs do not need deep reasoning
		params.OutputConfig = anthropic.OutputConfigParam{Effort: anthropic.OutputConfigEffortLow}
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	resp, err := c.client.Messages.New(timeoutCtx, params,
		option.WithHeaderAdd("anthropic-beta", serverSideFallbackBeta),
		option.WithJSONSet("fallbacks", "default"),
	)
	if err != nil {
		var apiErr *anthropic.Error
		if errors.As(err, &apiErr) {
			logger.ErrorCtx(ctx, "claude api error",
				zap.Int("status_code", apiErr.StatusCode),
				zap.String("model", c.model),
			)
		}
		return nil, NewProviderError("claude", err, "failed to generate response")
	}

	if resp.StopReason == anthropic.StopReasonRefusal {
		return nil, NewProviderError("claude", fmt.Errorf("refusal: %s", resp.StopDetails.Category), "request declined by safety classifier")
	}

	var text strings.Builder
	for _, block := range resp.Content {
		if t, ok := block.AsAny().(anthropic.TextBlock); ok {
			text.WriteString(t.Text)
		}
	}
	if resp.StopReason == anthropic.StopReasonMaxTokens {
		logger.WarnCtx(ctx, "claude response hit max_tokens", zap.Int("max_tokens", maxTokens))
	}

	inputTokens := int(resp.Usage.InputTokens + resp.Usage.CacheReadInputTokens + resp.Usage.CacheCreationInputTokens)
	outputTokens := int(resp.Usage.OutputTokens)
	response := &GenerateResponse{
		Text:         text.String(),
		Truncated:    resp.StopReason == anthropic.StopReasonMaxTokens,
		InputTokens:  inputTokens,
		OutputTokens: outputTokens,
		TotalTokens:  inputTokens + outputTokens,
		Model:        string(resp.Model),
		Duration:     time.Since(startTime),
		Provider:     "claude",
	}

	logger.InfoCtx(ctx, "claude response generated",
		zap.String("model", response.Model),
		zap.Int("input_tokens", inputTokens),
		zap.Int64("cache_read_tokens", resp.Usage.CacheReadInputTokens),
		zap.Int("output_tokens", outputTokens),
		zap.Duration("duration", response.Duration),
	)
	return response, nil
}

// buildClaudeContent converts the request text and media into content blocks.
// Media precedes text, as the API recommends.
func buildClaudeContent(req *GenerateRequest) ([]anthropic.ContentBlockParamUnion, error) {
	blocks := make([]anthropic.ContentBlockParamUnion, 0, len(req.Media)+1)
	for _, m := range req.Media {
		mime := strings.ToLower(m.MimeType)
		data := base64.StdEncoding.EncodeToString(m.Data)
		switch {
		case mime == "image/jpeg" || mime == "image/png" || mime == "image/gif" || mime == "image/webp":
			blocks = append(blocks, anthropic.NewImageBlockBase64(mime, data))
		case mime == "application/pdf":
			blocks = append(blocks, anthropic.NewDocumentBlock(anthropic.Base64PDFSourceParam{Data: data}))
		case strings.HasPrefix(mime, "text/") || mime == "application/json" || mime == "application/fhir+json":
			blocks = append(blocks, anthropic.NewDocumentBlock(anthropic.PlainTextSourceParam{Data: string(m.Data)}))
		default:
			return nil, fmt.Errorf("claude does not accept %s input", m.MimeType)
		}
	}
	if strings.TrimSpace(req.MessageText) != "" {
		blocks = append(blocks, anthropic.NewTextBlock(req.MessageText))
	}
	if len(blocks) == 0 {
		return nil, fmt.Errorf("empty request")
	}
	return blocks, nil
}

// Name returns the provider name
func (c *ClaudeProvider) Name() string {
	return "claude"
}

// HealthCheck verifies the API key and model by retrieving the model
func (c *ClaudeProvider) HealthCheck(ctx context.Context) error {
	if _, err := c.client.Models.Get(ctx, c.model, anthropic.ModelGetParams{}); err != nil {
		return NewProviderError("claude", err, "health check failed")
	}
	return nil
}
