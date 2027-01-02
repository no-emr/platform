package config

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	// Save original env vars
	originalEnv := make(map[string]string)
	envVars := []string{
		"ENVIRONMENT", "SERVICE_NAME",
		"KAFKA_BROKERS",
		"DATABASE_URL", "AI_PRIMARY_PROVIDER",
	}
	for _, key := range envVars {
		originalEnv[key] = os.Getenv(key)
	}

	// Restore env vars after test
	defer func() {
		for key, value := range originalEnv {
			if value == "" {
				os.Unsetenv(key)
			} else {
				os.Setenv(key, value)
			}
		}
	}()

	tests := []struct {
		name    string
		setup   func()
		wantErr bool
	}{
		{
			name: "valid api config",
			setup: func() {
				os.Setenv("SERVICE_NAME", "api")
				os.Setenv("KAFKA_BROKERS", "localhost:9092")
				os.Setenv("DATABASE_URL", "postgresql://user:pass@localhost/db")
				os.Setenv("VAULT_DEFAULT_KEK", "local://dev")
				os.Setenv("VAULT_LOCAL_KEK", "a2V5")
			},
			wantErr: false,
		},
		{
			name: "another service name validates nothing service-specific",
			setup: func() {
				os.Setenv("SERVICE_NAME", "bus")
			},
			wantErr: false,
		},
		{
			name: "valid processor config",
			setup: func() {
				os.Setenv("SERVICE_NAME", "processor")
				os.Setenv("DATABASE_URL", "postgresql://user:pass@localhost/db")
				os.Setenv("AI_PRIMARY_PROVIDER", "claude")
				os.Setenv("VAULT_DEFAULT_KEK", "local://dev")
				os.Setenv("VAULT_LOCAL_KEK", "a2V5")
			},
			wantErr: false,
		},
		{
			name: "missing service name",
			setup: func() {
				os.Unsetenv("SERVICE_NAME")
			},
			wantErr: true,
		},
		{
			name: "processor missing database url",
			setup: func() {
				os.Setenv("SERVICE_NAME", "processor")
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Clear all env vars first
			for _, key := range envVars {
				os.Unsetenv(key)
			}

			// Setup test-specific env vars
			tt.setup()

			cfg, err := Load()
			if (err != nil) != tt.wantErr {
				t.Errorf("Load() error = %v, wantErr %v", err, tt.wantErr)
				return
			}

			if !tt.wantErr && cfg == nil {
				t.Error("Load() returned nil config without error")
			}
		})
	}
}

func TestConfig_Validate(t *testing.T) {
	kafka := KafkaConfig{Brokers: []string{"localhost:9092"}}
	bus := BusConfig{Provider: "kafka", MaxDeliveryAttempts: 5, RetryMinBackoff: 10 * time.Second, RetryMaxBackoff: 600 * time.Second}
	database := DatabaseConfig{DSN: "postgresql://user:pass@localhost/db"}
	local := VaultConfig{Provider: "local", DefaultKEK: "local://dev", LocalKEK: "a2V5"}

	tests := []struct {
		name    string
		config  *Config
		wantErr bool
	}{
		{
			name:    "valid api config",
			config:  &Config{Service: ServiceConfig{Name: "api"}, Bus: bus, Kafka: kafka, Database: database, Vault: local},
			wantErr: false,
		},
		{
			name:    "api without a vault KEK",
			config:  &Config{Service: ServiceConfig{Name: "api"}, Bus: bus, Kafka: kafka, Database: database},
			wantErr: true,
		},
		{
			name: "local vault without its key",
			config: &Config{Service: ServiceConfig{Name: "api"}, Bus: bus, Kafka: kafka, Database: database,
				Vault: VaultConfig{Provider: "local", DefaultKEK: "local://dev"}},
			wantErr: true,
		},
		{
			name: "unknown vault provider",
			config: &Config{Service: ServiceConfig{Name: "api"}, Bus: bus, Kafka: kafka, Database: database,
				Vault: VaultConfig{Provider: "other", DefaultKEK: "local://dev", LocalKEK: "a2V5"}},
			wantErr: true,
		},
		{
			name:    "api missing database url",
			config:  &Config{Service: ServiceConfig{Name: "api"}, Kafka: kafka},
			wantErr: true,
		},
		{
			name:    "processor missing ai provider",
			config:  &Config{Service: ServiceConfig{Name: "processor"}, Bus: bus, Kafka: kafka, Database: database},
			wantErr: true,
		},
		{
			name:    "mcp-server missing database url",
			config:  &Config{Service: ServiceConfig{Name: "mcp-server"}},
			wantErr: true,
		},
		{
			name:    "api without a bus provider",
			config:  &Config{Service: ServiceConfig{Name: "api"}, Kafka: kafka, Database: database, Vault: local},
			wantErr: true,
		},
		{
			name: "unknown bus provider",
			config: &Config{Service: ServiceConfig{Name: "api"}, Database: database, Vault: local,
				Bus: BusConfig{Provider: "other", MaxDeliveryAttempts: 5, RetryMaxBackoff: time.Minute}},
			wantErr: true,
		},
		{
			name: "no delivery attempts",
			config: &Config{Service: ServiceConfig{Name: "api"}, Database: database, Vault: local,
				Bus: BusConfig{Provider: "kafka", MaxDeliveryAttempts: 0, RetryMaxBackoff: time.Minute}, Kafka: kafka},
			wantErr: true,
		},
		{
			name:    "missing service name",
			config:  &Config{},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.config.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestConfig_IsDevelopment(t *testing.T) {
	tests := []struct {
		name        string
		environment string
		want        bool
	}{
		{"development", "development", true},
		{"dev", "dev", true},
		{"local", "local", true},
		{"production", "production", false},
		{"staging", "staging", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &Config{Environment: tt.environment}
			if got := cfg.IsDevelopment(); got != tt.want {
				t.Errorf("IsDevelopment() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestGetEnv(t *testing.T) {
	os.Setenv("TEST_KEY", "test-value")
	defer os.Unsetenv("TEST_KEY")

	tests := []struct {
		name         string
		key          string
		defaultValue string
		want         string
	}{
		{"existing key", "TEST_KEY", "default", "test-value"},
		{"non-existing key", "NON_EXISTING", "default", "default"},
		{"empty default", "NON_EXISTING", "", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := getEnv(tt.key, tt.defaultValue)
			if got != tt.want {
				t.Errorf("getEnv() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestGetEnvAsInt(t *testing.T) {
	tests := []struct {
		name         string
		key          string
		value        string
		defaultValue int
		want         int
	}{
		{"valid integer", "TEST_INT", "42", 10, 42},
		{"non-existing key", "NON_EXISTING_INT", "", 10, 10},
		{"invalid integer", "TEST_INVALID", "not-a-number", 10, 10},
		{"empty string", "TEST_EMPTY", "", 10, 10},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.value != "" {
				os.Setenv(tt.key, tt.value)
				defer os.Unsetenv(tt.key)
			}

			got := getEnvAsInt(tt.key, tt.defaultValue)
			if got != tt.want {
				t.Errorf("getEnvAsInt() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestGetEnvAsDuration(t *testing.T) {
	tests := []struct {
		name         string
		key          string
		value        string
		defaultValue time.Duration
		want         time.Duration
	}{
		{"valid duration", "TEST_DUR", "5s", 1 * time.Second, 5 * time.Second},
		{"non-existing key", "NON_EXISTING_DUR", "", 1 * time.Second, 1 * time.Second},
		{"invalid duration", "TEST_INVALID_DUR", "not-a-duration", 1 * time.Second, 1 * time.Second},
		{"complex duration", "TEST_COMPLEX", "1h30m", 1 * time.Second, 90 * time.Minute},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.value != "" {
				os.Setenv(tt.key, tt.value)
				defer os.Unsetenv(tt.key)
			}

			got := getEnvAsDuration(tt.key, tt.defaultValue)
			if got != tt.want {
				t.Errorf("getEnvAsDuration() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestGetEnvAsSlice(t *testing.T) {
	tests := []struct {
		name         string
		key          string
		value        string
		defaultValue []string
		want         []string
	}{
		{
			name:         "single value",
			key:          "TEST_SLICE",
			value:        "value1",
			defaultValue: []string{"default"},
			want:         []string{"value1"},
		},
		{
			name:         "multiple values",
			key:          "TEST_SLICE",
			value:        "value1,value2,value3",
			defaultValue: []string{"default"},
			want:         []string{"value1", "value2", "value3"},
		},
		{
			name:         "non-existing key",
			key:          "NON_EXISTING_SLICE",
			value:        "",
			defaultValue: []string{"default1", "default2"},
			want:         []string{"default1", "default2"},
		},
		{
			name:         "empty string",
			key:          "TEST_EMPTY_SLICE",
			value:        "",
			defaultValue: []string{"default"},
			want:         []string{"default"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.value != "" {
				os.Setenv(tt.key, tt.value)
			} else {
				os.Unsetenv(tt.key)
			}
			defer os.Unsetenv(tt.key)

			got := getEnvAsSlice(tt.key, tt.defaultValue)
			if len(got) != len(tt.want) {
				t.Errorf("getEnvAsSlice() length = %v, want %v", len(got), len(tt.want))
				return
			}

			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("getEnvAsSlice()[%d] = %v, want %v", i, got[i], tt.want[i])
				}
			}
		})
	}
}

func TestSettingsFromFiles(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/kek"
	if err := os.WriteFile(path, []byte("c2VjcmV0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VAULT_LOCAL_KEK", "")
	t.Setenv("VAULT_LOCAL_KEK_FILE", path)
	t.Setenv("ADMIN_TOKENS_FILE", path)
	if got := getEnv("VAULT_LOCAL_KEK", ""); got != "c2VjcmV0" {
		t.Errorf("from file = %q", got)
	}
	if got := getEnvAsSlice("ADMIN_TOKENS", nil); len(got) != 1 || got[0] != "c2VjcmV0" {
		t.Errorf("slice from file = %v", got)
	}
	t.Setenv("VAULT_LOCAL_KEK", "direct")
	if got := getEnv("VAULT_LOCAL_KEK", ""); got != "direct" {
		t.Errorf("the variable should win over the file: %q", got)
	}
	t.Setenv("CLAUDE_API_KEY_FILE", dir+"/missing")
	if got := getEnv("CLAUDE_API_KEY", "none"); got != "none" {
		t.Errorf("a missing file = %q, want the default", got)
	}
	t.Setenv("CLAUDE_API_KEY_FILE", dir) // a directory: exists, cannot be read
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "CLAUDE_API_KEY_FILE") {
		t.Errorf("an unreadable _FILE = %v", err)
	}
}

func TestValidateWorker(t *testing.T) {
	for _, c := range []struct {
		cfg Config
		ok  bool
	}{
		{Config{}, true},
		{Config{Worker: WorkerConfig{Mode: "poll"}}, true},
		{Config{Worker: WorkerConfig{Mode: "drain", DrainBudget: time.Minute}, Bus: BusConfig{Provider: "postgres"}}, true},
		{Config{Worker: WorkerConfig{Mode: "drain", DrainBudget: time.Minute}, Bus: BusConfig{Provider: "kafka"}}, false},
		{Config{Worker: WorkerConfig{Mode: "drain"}, Bus: BusConfig{Provider: "postgres"}}, false},
		{Config{Worker: WorkerConfig{Mode: "push"}}, false},
		{Config{Wake: WakeConfig{Queue: "projects/p/locations/r/queues/q"}}, false},
	} {
		if err := c.cfg.ValidateWorker(); (err == nil) != c.ok {
			t.Errorf("%+v %+v: %v", c.cfg.Worker, c.cfg.Wake, err)
		}
	}
}
