package ai

import (
	"fmt"

	"github.com/no-emr/platform/pkg/config"
)

// FromConfig builds the configured provider: the primary one, wrapped with a
// fallback when AI_FALLBACK_PROVIDER names a different provider. "claude"
// and "openai" (any OpenAI-compatible server) ship; another provider
// implements Provider and is added here.
func FromConfig(cfg config.AIConfig) (Provider, error) {
	primary, err := newProvider(cfg, cfg.PrimaryProvider)
	if err != nil {
		return nil, fmt.Errorf("primary AI provider: %w", err)
	}
	if cfg.FallbackProvider == "" || cfg.FallbackProvider == cfg.PrimaryProvider {
		return primary, nil
	}
	fallback, err := newProvider(cfg, cfg.FallbackProvider)
	if err != nil {
		return nil, fmt.Errorf("fallback AI provider: %w", err)
	}
	return NewMultiProvider(primary, fallback), nil
}

func newProvider(cfg config.AIConfig, name string) (Provider, error) {
	switch name {
	case "claude":
		return NewClaudeProvider(ClaudeConfig{
			APIKey:    cfg.ClaudeAPIKey,
			Model:     cfg.ClaudeModel,
			MaxTokens: cfg.MaxTokens,
			Timeout:   cfg.Timeout,
		})
	case "openai":
		return NewOpenAIProvider(OpenAIConfig{
			BaseURL:   cfg.OpenAIBaseURL,
			APIKey:    cfg.OpenAIAPIKey,
			Model:     cfg.OpenAIModel,
			MaxTokens: cfg.MaxTokens,
			Timeout:   cfg.Timeout,
		})
	default:
		return nil, fmt.Errorf("unsupported AI provider %q", name)
	}
}
