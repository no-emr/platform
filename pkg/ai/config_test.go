package ai

import (
	"testing"

	"github.com/no-emr/platform/pkg/config"
)

func TestFromConfig(t *testing.T) {
	p, err := FromConfig(config.AIConfig{PrimaryProvider: "claude", ClaudeAPIKey: "k"})
	if err != nil || p.Name() != "claude" {
		t.Fatalf("claude: %v %v", p, err)
	}
	if _, err := FromConfig(config.AIConfig{PrimaryProvider: "other"}); err == nil {
		t.Error("unknown provider accepted")
	}
	if _, err := FromConfig(config.AIConfig{PrimaryProvider: "claude"}); err == nil {
		t.Error("claude without a key accepted")
	}
}

func TestFromConfigOpenAI(t *testing.T) {
	p, err := FromConfig(config.AIConfig{PrimaryProvider: "openai", OpenAIModel: "m", OpenAIBaseURL: "http://localhost:11434/v1"})
	if err != nil || p.Name() != "openai" {
		t.Fatalf("openai: %v %v", p, err)
	}
	if _, err := FromConfig(config.AIConfig{PrimaryProvider: "openai"}); err == nil {
		t.Error("openai without a model accepted")
	}
	// Claude first, an OpenAI-compatible server as fallback
	p, err = FromConfig(config.AIConfig{PrimaryProvider: "claude", ClaudeAPIKey: "k", FallbackProvider: "openai", OpenAIModel: "m"})
	if err != nil || p.Name() == "claude" {
		t.Errorf("fallback = %v %v", p, err)
	}
}
