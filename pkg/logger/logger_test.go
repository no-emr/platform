package logger

import (
	"context"
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func TestInitialize(t *testing.T) {
	tests := []struct {
		name        string
		environment string
		wantErr     bool
	}{
		{
			name:        "development environment",
			environment: "development",
			wantErr:     false,
		},
		{
			name:        "production environment",
			environment: "production",
			wantErr:     false,
		},
		{
			name:        "dev shorthand",
			environment: "dev",
			wantErr:     false,
		},
		{
			name:        "prod shorthand",
			environment: "prod",
			wantErr:     false,
		},
		{
			name:        "unknown environment defaults to production",
			environment: "staging",
			wantErr:     false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Initialize(tt.environment)
			if (err != nil) != tt.wantErr {
				t.Errorf("Initialize() error = %v, wantErr %v", err, tt.wantErr)
			}

			// Verify logger is initialized
			logger := GetLogger()
			if logger == nil {
				t.Error("GetLogger() returned nil after Initialize()")
			}
		})
	}
}

func TestGetLogger(t *testing.T) {
	// Reset global logger
	globalLogger = nil

	// Should return no-op logger if not initialized
	logger := GetLogger()
	if logger == nil {
		t.Error("GetLogger() returned nil, expected no-op logger")
	}

	// Initialize and verify we get a real logger
	if err := Initialize("development"); err != nil {
		t.Fatalf("Failed to initialize logger: %v", err)
	}

	logger = GetLogger()
	if logger == nil {
		t.Error("GetLogger() returned nil after initialization")
	}
}

func TestWithContext(t *testing.T) {
	// Setup: create a test logger with observer
	core, recorded := observer.New(zapcore.InfoLevel)
	testLogger := zap.New(core)
	globalLogger = testLogger

	tests := []struct {
		name           string
		setupContext   func() context.Context
		wantTenantID   bool
		wantRequestID  bool
		tenantIDValue  string
		requestIDValue string
	}{
		{
			name: "context with tenant_id",
			setupContext: func() context.Context {
				return WithTenantID(context.Background(), "tenant-123")
			},
			wantTenantID:  true,
			tenantIDValue: "tenant-123",
		},
		{
			name: "context with request_id",
			setupContext: func() context.Context {
				return WithRequestID(context.Background(), "req-456")
			},
			wantRequestID:  true,
			requestIDValue: "req-456",
		},
		{
			name: "context with both tenant_id and request_id",
			setupContext: func() context.Context {
				ctx := WithTenantID(context.Background(), "tenant-123")
				return WithRequestID(ctx, "req-456")
			},
			wantTenantID:   true,
			wantRequestID:  true,
			tenantIDValue:  "tenant-123",
			requestIDValue: "req-456",
		},
		{
			name: "empty context",
			setupContext: func() context.Context {
				return context.Background()
			},
			wantTenantID:  false,
			wantRequestID: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorded.TakeAll() // Clear previous logs

			ctx := tt.setupContext()
			logger := WithContext(ctx)

			// Log a test message
			logger.Info("test message")

			// Verify the logged entry
			logs := recorded.All()
			if len(logs) != 1 {
				t.Fatalf("Expected 1 log entry, got %d", len(logs))
			}

			entry := logs[0]

			// Check for tenant_id field
			if tt.wantTenantID {
				found := false
				for _, field := range entry.Context {
					if field.Key == "tenant_id" && field.String == tt.tenantIDValue {
						found = true
						break
					}
				}
				if !found {
					t.Errorf("Expected tenant_id field with value %s", tt.tenantIDValue)
				}
			}

			// Check for request_id field
			if tt.wantRequestID {
				found := false
				for _, field := range entry.Context {
					if field.Key == "request_id" && field.String == tt.requestIDValue {
						found = true
						break
					}
				}
				if !found {
					t.Errorf("Expected request_id field with value %s", tt.requestIDValue)
				}
			}
		})
	}
}

func TestConvenienceFunctions(t *testing.T) {
	// Setup: create a test logger with observer
	core, recorded := observer.New(zapcore.DebugLevel)
	testLogger := zap.New(core)
	globalLogger = testLogger

	t.Run("Info", func(t *testing.T) {
		recorded.TakeAll()
		Info("info message", zap.String("key", "value"))

		logs := recorded.All()
		if len(logs) != 1 {
			t.Fatalf("Expected 1 log entry, got %d", len(logs))
		}
		if logs[0].Message != "info message" {
			t.Errorf("Expected message 'info message', got '%s'", logs[0].Message)
		}
	})

	t.Run("InfoCtx", func(t *testing.T) {
		recorded.TakeAll()
		ctx := WithTenantID(context.Background(), "tenant-123")
		InfoCtx(ctx, "info context message")

		logs := recorded.All()
		if len(logs) != 1 {
			t.Fatalf("Expected 1 log entry, got %d", len(logs))
		}

		// Verify tenant_id is included
		found := false
		for _, field := range logs[0].Context {
			if field.Key == "tenant_id" {
				found = true
				break
			}
		}
		if !found {
			t.Error("Expected tenant_id field in context")
		}
	})

	t.Run("Warn", func(t *testing.T) {
		recorded.TakeAll()
		Warn("warn message")

		logs := recorded.All()
		if len(logs) != 1 {
			t.Fatalf("Expected 1 log entry, got %d", len(logs))
		}
		if logs[0].Level != zapcore.WarnLevel {
			t.Errorf("Expected warn level, got %v", logs[0].Level)
		}
	})

	t.Run("Error", func(t *testing.T) {
		recorded.TakeAll()
		Error("error message")

		logs := recorded.All()
		if len(logs) != 1 {
			t.Fatalf("Expected 1 log entry, got %d", len(logs))
		}
		if logs[0].Level != zapcore.ErrorLevel {
			t.Errorf("Expected error level, got %v", logs[0].Level)
		}
	})

	t.Run("Debug", func(t *testing.T) {
		recorded.TakeAll()
		Debug("debug message")

		logs := recorded.All()
		if len(logs) != 1 {
			t.Fatalf("Expected 1 log entry, got %d", len(logs))
		}
		if logs[0].Level != zapcore.DebugLevel {
			t.Errorf("Expected debug level, got %v", logs[0].Level)
		}
	})
}

func TestContextHelpers(t *testing.T) {
	t.Run("WithTenantID and TenantIDFromContext", func(t *testing.T) {
		ctx := context.Background()
		tenantID := "tenant-abc-123"

		ctx = WithTenantID(ctx, tenantID)
		extracted := TenantIDFromContext(ctx)

		if extracted != tenantID {
			t.Errorf("Expected tenant_id %s, got %s", tenantID, extracted)
		}
	})

	t.Run("TenantIDFromContext with empty context", func(t *testing.T) {
		ctx := context.Background()
		extracted := TenantIDFromContext(ctx)

		if extracted != "" {
			t.Errorf("Expected empty string, got %s", extracted)
		}
	})

	t.Run("WithRequestID and RequestIDFromContext", func(t *testing.T) {
		ctx := context.Background()
		requestID := "req-xyz-789"

		ctx = WithRequestID(ctx, requestID)
		extracted := RequestIDFromContext(ctx)

		if extracted != requestID {
			t.Errorf("Expected request_id %s, got %s", requestID, extracted)
		}
	})

	t.Run("RequestIDFromContext with empty context", func(t *testing.T) {
		ctx := context.Background()
		extracted := RequestIDFromContext(ctx)

		if extracted != "" {
			t.Errorf("Expected empty string, got %s", extracted)
		}
	})
}
