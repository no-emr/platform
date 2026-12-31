package logger

import (
	"context"

	"go.uber.org/zap"
)

// Context keys for extracting values from context
type contextKey string

const (
	// TenantIDKey is the context key for tenant ID
	TenantIDKey contextKey = "tenant_id"
	// RequestIDKey is the context key for request ID
	RequestIDKey contextKey = "request_id"
)

var (
	// globalLogger is the application-wide logger instance
	globalLogger *zap.Logger
)

// Initialize sets up the global logger based on environment
// Use "development" for human-readable logs, "production" for JSON logs
func Initialize(environment string) error {
	var (
		logger *zap.Logger
		err    error
	)

	switch environment {
	case "development", "dev", "local":
		logger, err = zap.NewDevelopment()
	case "production", "prod":
		logger, err = zap.NewProduction()
	default:
		// Default to production config
		logger, err = zap.NewProduction()
	}

	if err != nil {
		return err
	}

	globalLogger = logger
	return nil
}

// Sync flushes any buffered log entries
// Should be called before application exit
func Sync() error {
	if globalLogger != nil {
		return globalLogger.Sync()
	}
	return nil
}

// GetLogger returns the global logger instance
// Useful for passing to libraries that need a logger
func GetLogger() *zap.Logger {
	if globalLogger == nil {
		// Fallback to no-op logger if not initialized
		globalLogger = zap.NewNop()
	}
	return globalLogger
}

// WithContext extracts context values and adds them as fields to the logger
// Automatically includes tenant_id and request_id if present in context
func WithContext(ctx context.Context, fields ...zap.Field) *zap.Logger {
	logger := GetLogger()

	// Extract tenant ID from context
	if tenantID, ok := ctx.Value(TenantIDKey).(string); ok && tenantID != "" {
		fields = append(fields, zap.String("tenant_id", tenantID))
	}

	// Extract request ID from context
	if requestID, ok := ctx.Value(RequestIDKey).(string); ok && requestID != "" {
		fields = append(fields, zap.String("request_id", requestID))
	}

	return logger.With(fields...)
}

// Convenience functions for common logging patterns

// Info logs an info-level message
func Info(msg string, fields ...zap.Field) {
	GetLogger().Info(msg, fields...)
}

// InfoCtx logs an info-level message with context values
func InfoCtx(ctx context.Context, msg string, fields ...zap.Field) {
	WithContext(ctx, fields...).Info(msg)
}

// Warn logs a warning-level message
func Warn(msg string, fields ...zap.Field) {
	GetLogger().Warn(msg, fields...)
}

// WarnCtx logs a warning-level message with context values
func WarnCtx(ctx context.Context, msg string, fields ...zap.Field) {
	WithContext(ctx, fields...).Warn(msg)
}

// Error logs an error-level message
func Error(msg string, fields ...zap.Field) {
	GetLogger().Error(msg, fields...)
}

// ErrorCtx logs an error-level message with context values
func ErrorCtx(ctx context.Context, msg string, fields ...zap.Field) {
	WithContext(ctx, fields...).Error(msg)
}

// Debug logs a debug-level message
func Debug(msg string, fields ...zap.Field) {
	GetLogger().Debug(msg, fields...)
}

// DebugCtx logs a debug-level message with context values
func DebugCtx(ctx context.Context, msg string, fields ...zap.Field) {
	WithContext(ctx, fields...).Debug(msg)
}

// Fatal logs a fatal-level message and exits
func Fatal(msg string, fields ...zap.Field) {
	GetLogger().Fatal(msg, fields...)
}

// Context helper functions

// WithTenantID adds tenant_id to context
func WithTenantID(ctx context.Context, tenantID string) context.Context {
	return context.WithValue(ctx, TenantIDKey, tenantID)
}

// WithRequestID adds request_id to context
func WithRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, RequestIDKey, requestID)
}

// TenantIDFromContext extracts tenant_id from context
func TenantIDFromContext(ctx context.Context) string {
	if tenantID, ok := ctx.Value(TenantIDKey).(string); ok {
		return tenantID
	}
	return ""
}

// RequestIDFromContext extracts request_id from context
func RequestIDFromContext(ctx context.Context) string {
	if requestID, ok := ctx.Value(RequestIDKey).(string); ok {
		return requestID
	}
	return ""
}
