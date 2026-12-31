package ai

import (
	"context"
	"time"
)

// Provider is the interface that all AI providers must implement
type Provider interface {
	// Generate generates an AI response for the given request
	Generate(ctx context.Context, req *GenerateRequest) (*GenerateResponse, error)

	// Name returns the provider name (e.g., "claude")
	Name() string

	// HealthCheck checks if the provider is healthy and reachable
	HealthCheck(ctx context.Context) error
}

// GenerateRequest is one single-turn model request
type GenerateRequest struct {
	// TenantID the request is made for
	TenantID string

	// User message
	MessageText string

	// Binary inputs (optional, for multimodal models)
	Media []Media

	// JSONOutput asks the provider to return a single JSON object
	JSONOutput bool

	// LowEffort asks for a short answer without deep reasoning. JSONOutput implies it.
	LowEffort bool

	// Generation parameters
	MaxTokens    int
	Temperature  float64
	SystemPrompt string
}

// GenerateResponse represents the AI provider response
type GenerateResponse struct {
	// Generated response text
	Text string

	// Truncated is true when the answer was cut off at MaxTokens
	Truncated bool

	// Token usage (for billing/monitoring)
	InputTokens  int
	OutputTokens int
	TotalTokens  int

	// Model used
	Model string

	// Processing time
	Duration time.Duration

	// Provider name
	Provider string
}

// Media is a binary input with its real MIME type
type Media struct {
	Data     []byte
	MimeType string
}

// ProviderError represents an error from an AI provider
type ProviderError struct {
	Provider string
	Err      error
	Message  string
}

func (e *ProviderError) Error() string {
	if e.Message != "" {
		return e.Provider + ": " + e.Message
	}
	return e.Provider + ": " + e.Err.Error()
}

func (e *ProviderError) Unwrap() error {
	return e.Err
}

// NewProviderError creates a new provider error
func NewProviderError(provider string, err error, message string) *ProviderError {
	return &ProviderError{
		Provider: provider,
		Err:      err,
		Message:  message,
	}
}
