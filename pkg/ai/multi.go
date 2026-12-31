package ai

import (
	"context"
	"fmt"

	"github.com/no-emr/platform/pkg/logger"
	"go.uber.org/zap"
)

// MultiProvider implements the Provider interface with primary/fallback logic
type MultiProvider struct {
	primary  Provider
	fallback Provider
}

// NewMultiProvider creates a new multi-provider with fallback
func NewMultiProvider(primary, fallback Provider) *MultiProvider {
	return &MultiProvider{
		primary:  primary,
		fallback: fallback,
	}
}

// Generate generates an AI response using primary provider with fallback
func (m *MultiProvider) Generate(ctx context.Context, req *GenerateRequest) (*GenerateResponse, error) {
	// Try primary provider
	logger.DebugCtx(ctx, "trying primary AI provider",
		zap.String("provider", m.primary.Name()),
	)

	resp, err := m.primary.Generate(ctx, req)
	if err == nil {
		logger.InfoCtx(ctx, "primary provider succeeded",
			zap.String("provider", m.primary.Name()),
		)
		return resp, nil
	}

	// Primary failed, log and try fallback
	logger.WarnCtx(ctx, "primary provider failed, trying fallback",
		zap.String("primary_provider", m.primary.Name()),
		zap.String("fallback_provider", m.fallback.Name()),
		zap.Error(err),
	)

	if m.fallback == nil {
		return nil, fmt.Errorf("primary provider failed and no fallback configured: %w", err)
	}

	// Try fallback provider
	resp, fallbackErr := m.fallback.Generate(ctx, req)
	if fallbackErr != nil {
		logger.ErrorCtx(ctx, "both primary and fallback providers failed",
			zap.String("primary_provider", m.primary.Name()),
			zap.String("fallback_provider", m.fallback.Name()),
			zap.Error(err),
			zap.NamedError("fallback_error", fallbackErr),
		)
		return nil, fmt.Errorf("all providers failed - primary: %w, fallback: %v", err, fallbackErr)
	}

	logger.InfoCtx(ctx, "fallback provider succeeded",
		zap.String("provider", m.fallback.Name()),
	)

	return resp, nil
}

// Name returns the provider name
func (m *MultiProvider) Name() string {
	fallbackName := "none"
	if m.fallback != nil {
		fallbackName = m.fallback.Name()
	}
	return fmt.Sprintf("multi(%s->%s)", m.primary.Name(), fallbackName)
}

// HealthCheck checks if at least one provider is healthy
func (m *MultiProvider) HealthCheck(ctx context.Context) error {
	// Check primary
	if err := m.primary.HealthCheck(ctx); err == nil {
		return nil // Primary is healthy
	}

	// Check fallback
	if m.fallback != nil {
		if err := m.fallback.HealthCheck(ctx); err == nil {
			logger.WarnCtx(ctx, "primary provider unhealthy but fallback is healthy",
				zap.String("primary", m.primary.Name()),
				zap.String("fallback", m.fallback.Name()),
			)
			return nil // Fallback is healthy
		}
	}

	return fmt.Errorf("all providers are unhealthy")
}
