package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds all application configuration
type Config struct {
	// Environment: development, staging, production
	Environment string

	// Service configuration
	Service ServiceConfig

	// External dependencies
	Bus      BusConfig
	Kafka    KafkaConfig
	Database DatabaseConfig
	AI       AIConfig
	Storage  StorageConfig
	Clinical ClinicalConfig
	MCP      MCPConfig
	API      APIConfig
	Vault    VaultConfig
	Webhook  WebhookConfig
	Worker   WorkerConfig
	Wake     WakeConfig
}

// WorkerConfig sets how the processor and dispatcher run
type WorkerConfig struct {
	// Mode: "poll" (the default) works in a loop; "drain" serves HTTP on
	// PORT and works only during a request to POST /drain, until nothing is
	// ready (Cloud Run with scale to zero). drain needs BUS_PROVIDER=postgres.
	Mode string
	// Port for drain mode (PORT, which Cloud Run sets)
	Port int
	// DrainBudget is how long one drain keeps taking new work
	DrainBudget time.Duration
}

// WakeConfig lets a service wake a worker in drain mode: a Cloud Tasks task
// that calls the worker's /drain, signed as ServiceAccount. Empty Queue
// turns waking off.
type WakeConfig struct {
	// Queue: projects/<project>/locations/<region>/queues/<queue>
	Queue string
	// ServiceAccount signs the OIDC token the worker's Cloud Run checks
	ServiceAccount string
	// ProcessorURL and DispatcherURL are the workers' base URLs
	ProcessorURL  string
	DispatcherURL string
	// Window groups wakes: one task per worker per window, run at its end
	Window time.Duration
}

// WebhookConfig tunes webhook delivery (cmd/dispatcher)
type WebhookConfig struct {
	// Timeout of one delivery attempt
	Timeout time.Duration
	// MaxAttempts before a delivery is given up
	MaxAttempts int
	// RetryMinBackoff and RetryMaxBackoff bound the wait between attempts (it doubles each time)
	RetryMinBackoff time.Duration
	RetryMaxBackoff time.Duration
	// Concurrency is how many deliveries one dispatcher sends at a time
	Concurrency int
	// AllowPrivate accepts http:// URLs and private addresses. For local
	// development: it lets a webhook reach services inside your network.
	AllowPrivate bool
}

// VaultConfig configures per-tenant encryption (pkg/vault)
type VaultConfig struct {
	// Provider holds the platform key: "local" (VAULT_LOCAL_KEK), "awskms"
	// (AWS KMS) or "gcpkms" (Google Cloud KMS)
	Provider string
	// DefaultKEK is the platform key-encryption key URI: local://<name>,
	// awskms://<key ARN> or gcpkms://projects/.../cryptoKeys/<key>
	DefaultKEK string
	// LocalKEK is the base64 32-byte local key. With a key service provider
	// it is optional, kept only to unwrap keys wrapped before the move.
	LocalKEK string
	// AWSKMSEndpoint and GCPKMSEndpoint override the key service endpoints (tests)
	AWSKMSEndpoint string
	GCPKMSEndpoint string
	// KeyCacheTTL bounds how long unwrapped tenant keys stay in memory
	KeyCacheTTL time.Duration
}

// TLSConfig configures a TLS client or server connection
type TLSConfig struct {
	Enabled bool
	// CAFile verifies the peer (server CA for clients; client CA for servers requiring client certs)
	CAFile string
	// CertFile/KeyFile: the server certificate, or the client certificate for mutual TLS
	CertFile string
	KeyFile  string
	// ServerName overrides the name verified on the server certificate (clients)
	ServerName string
}

// ServiceConfig holds service-specific configuration
type ServiceConfig struct {
	// Name of the service (api, processor, dispatcher, mcp-server, migrate, bus)
	Name string
}

// BusConfig selects and tunes the message bus (pkg/bus)
type BusConfig struct {
	// Provider is "postgres" (the default: the platform's own database) or
	// "kafka"; other transports implement pkg/bus.Publisher/Subscriber
	Provider string
	// PollInterval is how often a postgres subscriber looks for messages when idle
	PollInterval time.Duration
	// MaxDeliveryAttempts before a message goes to the dead-letter topic
	MaxDeliveryAttempts int
	// RetryMinBackoff and RetryMaxBackoff bound redelivery backoff
	RetryMinBackoff time.Duration
	RetryMaxBackoff time.Duration
	// DeadLetterTopic replaces bus.TopicDeadLetter; only tests set it
	DeadLetterTopic string
}

// KafkaConfig holds Kafka configuration
type KafkaConfig struct {
	Brokers []string

	// TLS to the brokers; client certificate for mutual TLS
	TLS TLSConfig

	// Consumer settings
	ConsumerGroup string
	MinBytes      int
	MaxBytes      int
	MaxWait       time.Duration

	// Producer settings
	BatchSize    int
	BatchTimeout time.Duration
	RequiredAcks int
	Compression  string
}

// DatabaseConfig holds PostgreSQL configuration
type DatabaseConfig struct {
	// Connection string: postgresql://user:pass@host:port/dbname?sslmode=require
	DSN string

	// Connection pool settings
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
	ConnMaxIdleTime time.Duration

	// AppRole is assumed (SET LOCAL ROLE) in tenant-scoped transactions so RLS applies.
	// Empty disables SET ROLE.
	AppRole string

	// Auth is how the services sign in: "password" (in DSN, the default),
	// "aws-iam" (an RDS IAM token per connection) or "gcp-iam" (a Cloud SQL
	// IAM access token per connection). With IAM, DSN carries no password.
	Auth string
	// AWSRegion is the RDS instance's region for aws-iam (default: the AWS
	// SDK's configured region)
	AWSRegion string
}

// AIConfig holds AI provider configuration
type AIConfig struct {
	// Primary provider: "claude" or "openai" (any OpenAI-compatible server);
	// other providers implement pkg/ai.Provider
	PrimaryProvider string

	// Fallback provider (optional)
	FallbackProvider string

	// Claude API configuration
	ClaudeAPIKey string
	ClaudeModel  string

	// OpenAI-compatible configuration: OpenAI, Azure OpenAI, Ollama, vLLM and others
	OpenAIBaseURL string
	OpenAIAPIKey  string
	OpenAIModel   string

	// AI request timeout
	Timeout time.Duration

	// Max tokens for responses
	MaxTokens int

	// Voice notes: an OpenAI-compatible /audio/transcriptions server. Empty
	// TranscribeBaseURL means voice notes are not read.
	TranscribeBaseURL string
	TranscribeAPIKey  string
	TranscribeModel   string
	TranscribePrompt  string
}

// StorageConfig selects where raw source bytes are stored. Every object is
// already sealed by the vault, whatever the backend.
type StorageConfig struct {
	// Backend: "file" (local disk, one host), "s3" (AWS S3 or an
	// S3-compatible store) or "gcs" (Google Cloud Storage)
	Backend string

	// Dir is the root directory for the file backend
	Dir string

	// Bucket and Prefix locate objects for s3 and gcs
	Bucket string
	Prefix string

	// S3Region, S3Endpoint (S3-compatible stores), S3PathStyle, and
	// server-side encryption on top of the vault's (S3SSE "AES256" or
	// "aws:kms" with S3SSEKMSKeyID)
	S3Region      string
	S3Endpoint    string
	S3PathStyle   bool
	S3SSE         string
	S3SSEKMSKeyID string
}

// ClinicalConfig holds clinical data pipeline configuration
type ClinicalConfig struct {
	// OntologyPath is the generated ontology JSON loaded at startup
	OntologyPath string

	// PromptsDir is the directory holding extraction/<source_type>.md prompt files
	PromptsDir string
}

// MCPConfig configures the MCP server
type MCPConfig struct {
	// Port for the Streamable HTTP transport
	Port int

	// Tokens maps bearer tokens to tenants as "sha256hex:tenant_id" pairs,
	// comma separated. Only token hashes are configured.
	Tokens []string

	// StdioTenant is the tenant for the stdio transport (local operator use)
	StdioTenant string

	// StdioScopes are the scopes of the stdio session (read, write, clinician)
	StdioScopes []string

	// TLS serves HTTPS; with CAFile set, clients must present a certificate signed by it
	TLS TLSConfig

	// PublicURL is the MCP endpoint as clients reach it (https://host/mcp).
	// With sign-in issuers set, it is named in the protected resource metadata
	// that tells MCP clients where people sign in.
	PublicURL string
}

// APIConfig configures the platform API (cmd/api)
type APIConfig struct {
	// Port to listen on
	Port int

	// AdminTokens are sha256 hashes of operator tokens for /v1/admin
	AdminTokens []string

	// MaxUploadBytes bounds document uploads
	MaxUploadBytes int64

	// TLS serves HTTPS; with CAFile set, clients must present a certificate signed by it
	TLS TLSConfig

	// SignInIssuers are the OpenID Connect issuers people and apps sign in
	// with, as "https://issuer|audience" entries. Empty: system keys only.
	SignInIssuers []string

	// DeletionWindow is how long an owner can cancel the deletion of their
	// record before it is erased (NOEMR_DELETION_WINDOW, default 72h)
	DeletionWindow time.Duration
}

// Load loads configuration from environment variables
func Load() (cfg *Config, err error) {
	// An unreadable *_FILE setting stops loading (see lookup)
	defer func() {
		if r := recover(); r != nil {
			msg, ok := r.(fileError)
			if !ok {
				panic(r)
			}
			cfg, err = nil, errors.New(string(msg))
		}
	}()
	cfg = &Config{
		Environment: getEnv("ENVIRONMENT", "development"),
		Service:     loadServiceConfig(),
		Bus:         loadBusConfig(),
		Kafka:       loadKafkaConfig(),
		Database:    loadDatabaseConfig(),
		AI:          loadAIConfig(),
		Storage:     loadStorageConfig(),
		Clinical:    loadClinicalConfig(),
		MCP:         loadMCPConfig(),
		API:         loadAPIConfig(),
		Vault:       loadVaultConfig(),
		Webhook:     loadWebhookConfig(),
		Worker: WorkerConfig{
			Mode:        getEnv("NOEMR_WORKER_MODE", "poll"),
			Port:        getEnvAsInt("PORT", 8080),
			DrainBudget: getEnvAsDuration("NOEMR_DRAIN_BUDGET", 5*time.Minute),
		},
		Wake: WakeConfig{
			Queue:          getEnv("NOEMR_WAKE_QUEUE", ""),
			ServiceAccount: getEnv("NOEMR_WAKE_SERVICE_ACCOUNT", ""),
			ProcessorURL:   getEnv("NOEMR_WAKE_PROCESSOR_URL", ""),
			DispatcherURL:  getEnv("NOEMR_WAKE_DISPATCHER_URL", ""),
			Window:         getEnvAsDuration("NOEMR_WAKE_WINDOW", 5*time.Second),
		},
	}

	// Validate required fields
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("config validation failed: %w", err)
	}

	return cfg, nil
}

// Validate checks if all required configuration is present
func (c *Config) Validate() error {
	// Service name is required
	if c.Service.Name == "" {
		return fmt.Errorf("SERVICE_NAME is required")
	}

	// Services have different requirements
	switch c.Service.Name {
	case "processor":
		if c.Database.DSN == "" {
			return fmt.Errorf("DATABASE_URL is required for processor")
		}
		if c.AI.PrimaryProvider == "" {
			return fmt.Errorf("AI_PRIMARY_PROVIDER is required")
		}

	case "mcp-server", "migrate", "api", "dispatcher":
		if c.Database.DSN == "" {
			return fmt.Errorf("DATABASE_URL is required for %s", c.Service.Name)
		}
	}

	if busServices[c.Service.Name] {
		if err := c.ValidateBus(); err != nil {
			return err
		}
	}

	if vaultServices[c.Service.Name] {
		if err := c.ValidateVault(); err != nil {
			return err
		}
	}

	if c.Service.Name == "dispatcher" {
		w := c.Webhook
		if w.Timeout <= 0 || w.MaxAttempts < 1 || w.RetryMinBackoff <= 0 || w.RetryMaxBackoff < w.RetryMinBackoff {
			return fmt.Errorf("WEBHOOK_TIMEOUT, WEBHOOK_MAX_ATTEMPTS and WEBHOOK_RETRY_MIN_BACKOFF must be positive, and WEBHOOK_RETRY_MAX_BACKOFF at least the minimum")
		}
	}
	return nil
}

// vaultServices read or write encrypted tenant data
var vaultServices = map[string]bool{"processor": true, "api": true, "mcp-server": true, "dispatcher": true}

// busServices publish or consume messages
var busServices = map[string]bool{"processor": true, "api": true, "dispatcher": true}

// ValidateBus checks the message bus settings
func (c *Config) ValidateBus() error {
	b := c.Bus
	switch b.Provider {
	case "kafka":
		if len(c.Kafka.Brokers) == 0 {
			return fmt.Errorf("KAFKA_BROKERS is required for BUS_PROVIDER=kafka")
		}
	case "postgres":
		if c.Database.DSN == "" {
			return fmt.Errorf("DATABASE_URL is required for BUS_PROVIDER=postgres")
		}
	default:
		return fmt.Errorf("BUS_PROVIDER must be postgres or kafka")
	}
	if b.MaxDeliveryAttempts < 1 {
		return fmt.Errorf("BUS_MAX_DELIVERY_ATTEMPTS must be at least 1")
	}
	if b.RetryMinBackoff < 0 || b.RetryMaxBackoff < b.RetryMinBackoff {
		return fmt.Errorf("BUS_RETRY_MIN_BACKOFF/BUS_RETRY_MAX_BACKOFF must satisfy 0 <= min <= max")
	}
	return nil
}

// ValidateWorker checks the processor's and dispatcher's run mode
func (c *Config) ValidateWorker() error {
	switch c.Worker.Mode {
	case "", "poll":
	case "drain":
		if c.Bus.Provider != "postgres" {
			return fmt.Errorf("NOEMR_WORKER_MODE=drain needs BUS_PROVIDER=postgres")
		}
		if c.Worker.DrainBudget <= 0 {
			return fmt.Errorf("NOEMR_DRAIN_BUDGET must be positive")
		}
	default:
		return fmt.Errorf("NOEMR_WORKER_MODE must be poll or drain")
	}
	if c.Wake.Queue != "" && c.Wake.ServiceAccount == "" {
		return fmt.Errorf("NOEMR_WAKE_QUEUE needs NOEMR_WAKE_SERVICE_ACCOUNT")
	}
	return nil
}

// ValidateVault checks the vault settings (required by services handling tenant data)
func (c *Config) ValidateVault() error {
	v := c.Vault
	if v.DefaultKEK == "" {
		return fmt.Errorf("VAULT_DEFAULT_KEK is required for %s", c.Service.Name)
	}
	switch v.Provider {
	case "local":
		if v.LocalKEK == "" || !strings.HasPrefix(v.DefaultKEK, "local://") {
			return fmt.Errorf("the local vault provider needs VAULT_LOCAL_KEK and VAULT_DEFAULT_KEK=local://<name>")
		}
	case "awskms":
		if !strings.HasPrefix(v.DefaultKEK, "awskms://arn:") {
			return fmt.Errorf("the awskms vault provider needs VAULT_DEFAULT_KEK=awskms://<key or alias ARN>")
		}
	case "gcpkms":
		if !strings.HasPrefix(v.DefaultKEK, "gcpkms://projects/") {
			return fmt.Errorf("the gcpkms vault provider needs VAULT_DEFAULT_KEK=gcpkms://projects/<p>/locations/<l>/keyRings/<r>/cryptoKeys/<k>")
		}
	default:
		return fmt.Errorf("VAULT_PROVIDER must be local, awskms or gcpkms")
	}
	return nil
}

// IsDevelopment returns true if running in development mode
func (c *Config) IsDevelopment() bool {
	return c.Environment == "development" || c.Environment == "dev" || c.Environment == "local"
}

// Helper functions to load specific config sections

func loadServiceConfig() ServiceConfig {
	return ServiceConfig{Name: getEnv("SERVICE_NAME", "")}
}

func loadBusConfig() BusConfig {
	return BusConfig{
		Provider:            getEnv("BUS_PROVIDER", "postgres"),
		PollInterval:        getEnvAsDuration("BUS_POLL_INTERVAL", 250*time.Millisecond),
		MaxDeliveryAttempts: getEnvAsInt("BUS_MAX_DELIVERY_ATTEMPTS", 5),
		RetryMinBackoff:     getEnvAsDuration("BUS_RETRY_MIN_BACKOFF", 10*time.Second),
		RetryMaxBackoff:     getEnvAsDuration("BUS_RETRY_MAX_BACKOFF", 600*time.Second),
	}
}

func loadKafkaConfig() KafkaConfig {
	brokers := getEnvAsSlice("KAFKA_BROKERS", []string{"localhost:9092"})

	return KafkaConfig{
		Brokers: brokers,
		// Empty: each service uses its consumer name (bus.Consumer*) as the group
		ConsumerGroup: getEnv("KAFKA_CONSUMER_GROUP", ""),
		MinBytes:      getEnvAsInt("KAFKA_MIN_BYTES", 1),
		MaxBytes:      getEnvAsInt("KAFKA_MAX_BYTES", 10485760), // 10MB
		MaxWait:       getEnvAsDuration("KAFKA_MAX_WAIT", 500*time.Millisecond),
		BatchSize:     getEnvAsInt("KAFKA_BATCH_SIZE", 100),
		BatchTimeout:  getEnvAsDuration("KAFKA_BATCH_TIMEOUT", 10*time.Millisecond),
		RequiredAcks:  getEnvAsInt("KAFKA_REQUIRED_ACKS", 1),
		Compression:   getEnv("KAFKA_COMPRESSION", "snappy"),
		TLS:           loadTLSConfig("KAFKA"),
	}
}

func loadDatabaseConfig() DatabaseConfig {
	return DatabaseConfig{
		DSN:             getEnv("DATABASE_URL", ""),
		MaxOpenConns:    getEnvAsInt("DB_MAX_OPEN_CONNS", 50),
		MaxIdleConns:    getEnvAsInt("DB_MAX_IDLE_CONNS", 10),
		ConnMaxLifetime: getEnvAsDuration("DB_CONN_MAX_LIFETIME", time.Hour),
		ConnMaxIdleTime: getEnvAsDuration("DB_CONN_MAX_IDLE_TIME", 10*time.Minute),
		Auth:            getEnv("DB_AUTH", "password"),
		AWSRegion:       getEnv("DB_AWS_REGION", ""),
		AppRole:         getEnv("DB_APP_ROLE", "noemr_app"),
	}
}

func loadVaultConfig() VaultConfig {
	return VaultConfig{
		Provider:    getEnv("VAULT_PROVIDER", "local"),
		DefaultKEK:  getEnv("VAULT_DEFAULT_KEK", ""),
		LocalKEK:    getEnv("VAULT_LOCAL_KEK", ""),
		KeyCacheTTL: getEnvAsDuration("VAULT_KEY_CACHE_TTL", 5*time.Minute),

		AWSKMSEndpoint: getEnv("VAULT_AWS_KMS_ENDPOINT", ""),
		GCPKMSEndpoint: getEnv("VAULT_GCP_KMS_ENDPOINT", ""),
	}
}

func loadWebhookConfig() WebhookConfig {
	return WebhookConfig{
		Timeout:         getEnvAsDuration("WEBHOOK_TIMEOUT", 10*time.Second),
		MaxAttempts:     getEnvAsInt("WEBHOOK_MAX_ATTEMPTS", 15),
		RetryMinBackoff: getEnvAsDuration("WEBHOOK_RETRY_MIN_BACKOFF", 10*time.Second),
		RetryMaxBackoff: getEnvAsDuration("WEBHOOK_RETRY_MAX_BACKOFF", 6*time.Hour),
		Concurrency:     getEnvAsInt("WEBHOOK_CONCURRENCY", 16),
		AllowPrivate:    getEnvAsBool("WEBHOOK_ALLOW_PRIVATE", false),
	}
}

func loadTLSConfig(prefix string) TLSConfig {
	return TLSConfig{
		Enabled:    getEnvAsBool(prefix+"_TLS_ENABLED", false),
		CAFile:     getEnv(prefix+"_TLS_CA_FILE", ""),
		CertFile:   getEnv(prefix+"_TLS_CERT_FILE", ""),
		KeyFile:    getEnv(prefix+"_TLS_KEY_FILE", ""),
		ServerName: getEnv(prefix+"_TLS_SERVER_NAME", ""),
	}
}

func loadStorageConfig() StorageConfig {
	return StorageConfig{
		Backend:       getEnv("STORAGE_BACKEND", "file"),
		Dir:           getEnv("STORAGE_DIR", "./data/sources"),
		Bucket:        getEnv("STORAGE_BUCKET", ""),
		Prefix:        getEnv("STORAGE_PREFIX", ""),
		S3Region:      getEnv("STORAGE_S3_REGION", ""),
		S3Endpoint:    getEnv("STORAGE_S3_ENDPOINT", ""),
		S3PathStyle:   getEnvAsBool("STORAGE_S3_PATH_STYLE", false),
		S3SSE:         getEnv("STORAGE_S3_SSE", ""),
		S3SSEKMSKeyID: getEnv("STORAGE_S3_SSE_KMS_KEY_ID", ""),
	}
}

func loadMCPConfig() MCPConfig {
	return MCPConfig{
		Port:        getEnvAsInt("MCP_PORT", 8085),
		Tokens:      getEnvAsSlice("MCP_TOKENS", nil),
		StdioTenant: getEnv("MCP_TENANT_ID", ""),
		StdioScopes: getEnvAsSlice("MCP_STDIO_SCOPES", []string{"read"}),
		TLS:         loadTLSConfig("MCP"),
		PublicURL:   getEnv("NOEMR_MCP_PUBLIC_URL", ""),
	}
}

func loadAPIConfig() APIConfig {
	return APIConfig{
		Port:           getEnvAsInt("API_PORT", 8086),
		AdminTokens:    getEnvAsSlice("ADMIN_TOKENS", nil),
		MaxUploadBytes: int64(getEnvAsInt("INGEST_MAX_BYTES", 20<<20)),
		TLS:            loadTLSConfig("API"),
		SignInIssuers:  getEnvAsSlice("NOEMR_OIDC_ISSUERS", nil),
		DeletionWindow: getEnvAsDuration("NOEMR_DELETION_WINDOW", 72*time.Hour),
	}
}

func loadClinicalConfig() ClinicalConfig {
	return ClinicalConfig{
		OntologyPath: getEnv("ONTOLOGY_PATH", "./ontology/tags.json"),
		PromptsDir:   getEnv("PROMPTS_DIR", "./prompts"),
	}
}

func loadAIConfig() AIConfig {
	return AIConfig{
		PrimaryProvider:  getEnv("AI_PRIMARY_PROVIDER", "claude"),
		FallbackProvider: getEnv("AI_FALLBACK_PROVIDER", ""),
		ClaudeAPIKey:     getEnv("CLAUDE_API_KEY", ""),
		ClaudeModel:      getEnv("CLAUDE_MODEL", "claude-opus-5-5"),
		OpenAIBaseURL:    getEnv("OPENAI_BASE_URL", ""),
		OpenAIAPIKey:     getEnv("OPENAI_API_KEY", ""),
		OpenAIModel:      getEnv("OPENAI_MODEL", ""),
		Timeout:          getEnvAsDuration("AI_TIMEOUT", 180*time.Second),
		MaxTokens:        getEnvAsInt("AI_MAX_TOKENS", 1024),

		TranscribeBaseURL: getEnv("TRANSCRIBE_BASE_URL", ""),
		TranscribeAPIKey:  getEnv("TRANSCRIBE_API_KEY", ""),
		TranscribeModel:   getEnv("TRANSCRIBE_MODEL", "whisper-1"),
		TranscribePrompt:  getEnv("TRANSCRIBE_PROMPT", ""),
	}
}

// Environment variable helper functions

type fileError string

// lookup reads a setting from key or, when key is unset, from the file named
// by key_FILE (Docker and Cloud Run secrets mounted as files). A missing
// file leaves the setting unset; a file that exists but cannot be read is a
// startup error.
func lookup(key string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	path := os.Getenv(key + "_FILE")
	if path == "" {
		return ""
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "" // a secret that was not provided, such as an unused model's key
	}
	if err != nil {
		panic(fileError(fmt.Sprintf("config: %s_FILE: %v", key, err)))
	}
	return strings.TrimRight(string(data), "\r\n")
}

func getEnv(key, defaultValue string) string {
	if value := lookup(key); value != "" {
		return value
	}
	return defaultValue
}

func getEnvAsInt(key string, defaultValue int) int {
	valueStr := lookup(key)
	if valueStr == "" {
		return defaultValue
	}

	value, err := strconv.Atoi(valueStr)
	if err != nil {
		return defaultValue
	}

	return value
}

func getEnvAsBool(key string, defaultValue bool) bool {
	valueStr := lookup(key)
	if valueStr == "" {
		return defaultValue
	}

	value, err := strconv.ParseBool(valueStr)
	if err != nil {
		return defaultValue
	}

	return value
}

func getEnvAsDuration(key string, defaultValue time.Duration) time.Duration {
	valueStr := lookup(key)
	if valueStr == "" {
		return defaultValue
	}

	value, err := time.ParseDuration(valueStr)
	if err != nil {
		return defaultValue
	}

	return value
}

func getEnvAsSlice(key string, defaultValue []string) []string {
	valueStr := lookup(key)
	if valueStr == "" {
		return defaultValue
	}

	// Split by comma
	var result []string
	start := 0
	for i := 0; i < len(valueStr); i++ {
		if valueStr[i] == ',' {
			if i > start {
				result = append(result, valueStr[start:i])
			}
			start = i + 1
		}
	}
	// Add the last element
	if start < len(valueStr) {
		result = append(result, valueStr[start:])
	}

	return result
}
