// Command api serves the NoEMR platform API: tenant onboarding (/v1/admin, operator
// token), and ingestion and record reads and writes (/v1/patients, /v1/tags, tenant API key).
//
//	api                      # listen on API_PORT
//	api hash-token <token>   # print the sha256 to put in ADMIN_TOKENS
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/no-emr/platform/internal/access"
	"github.com/no-emr/platform/internal/api"
	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/erase"
	"github.com/no-emr/platform/internal/export"
	"github.com/no-emr/platform/internal/inbox"
	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/internal/mcp"
	"github.com/no-emr/platform/internal/share"
	"github.com/no-emr/platform/internal/tenant"
	"github.com/no-emr/platform/internal/webhook"
	busprovider "github.com/no-emr/platform/pkg/bus/provider"
	"github.com/no-emr/platform/pkg/config"
	"github.com/no-emr/platform/pkg/db"
	"github.com/no-emr/platform/pkg/logger"
	"github.com/no-emr/platform/pkg/storage"
	"github.com/no-emr/platform/pkg/tlsconfig"
	"github.com/no-emr/platform/pkg/vault"
	"github.com/no-emr/platform/pkg/wake"
)

func main() {
	flag.Parse()
	if flag.Arg(0) == "hash-token" && flag.NArg() == 2 {
		fmt.Println(tenant.HashKey(flag.Arg(1)))
		return
	}

	if os.Getenv("SERVICE_NAME") == "" {
		os.Setenv("SERVICE_NAME", "api")
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to load configuration: %v\n", err)
		os.Exit(1)
	}
	environment := "production"
	if cfg.IsDevelopment() {
		environment = "development"
		gin.SetMode(gin.DebugMode)
	} else {
		gin.SetMode(gin.ReleaseMode)
	}
	if err := logger.Initialize(environment); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to initialize logger: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = logger.Sync() }()

	if len(cfg.API.AdminTokens) == 0 {
		logger.Warn("ADMIN_TOKENS not set: /v1/admin is disabled")
	}

	ontology, err := clinical.LoadOntology(cfg.Clinical.OntologyPath)
	if err != nil {
		logger.Fatal("failed to load ontology", zap.Error(err))
	}
	database, err := db.NewPostgres(cfg.Database)
	if err != nil {
		logger.Fatal("failed to connect to database", zap.Error(err))
	}
	defer database.Close()

	producer, err := busprovider.NewPublisher(context.Background(), cfg)
	if err != nil {
		logger.Fatal("failed to initialize bus publisher", zap.Error(err))
	}
	defer producer.Close()
	logger.Info("message bus initialized", zap.String("bus", busprovider.Describe(cfg)))
	// Workers in drain mode: a queued document wakes the processor, and a
	// write (events in the outbox) wakes the dispatcher
	waker, err := wake.New(context.Background(), cfg.Wake)
	if err != nil {
		logger.Fatal("failed to initialize waking", zap.Error(err))
	}
	producer = wake.Publisher(producer, waker)

	store, err := storage.New(context.Background(), cfg.Storage)
	if err != nil {
		logger.Fatal("failed to initialize storage", zap.Error(err))
	}
	defer store.Close()

	keys, err := vault.FromConfig(cfg.Vault, database)
	if err != nil {
		logger.Fatal("failed to initialize vault", zap.Error(err))
	}
	defer keys.Close()

	tenants := tenant.NewStore(database)
	facts := clinical.NewPostgresFactStore(database, keys)
	patients := clinical.NewPatientResolver(database).WithSealer(keys)
	artifacts := vault.NewArtifactStore(store, keys)
	tenantService := tenant.NewService(tenants).WithKeys(keys).WithArtifacts(artifacts)
	var signIn api.SignInVerifier
	if len(cfg.API.SignInIssuers) > 0 {
		issuers, err := access.ParseIssuers(cfg.API.SignInIssuers)
		if err != nil {
			logger.Fatal("invalid NOEMR_OIDC_ISSUERS", zap.Error(err))
		}
		for _, is := range issuers {
			if is.Loopback() {
				logger.Warn("a sign-in issuer uses plain http on this machine: local development only", zap.String("issuer", is.URL))
			}
		}
		verifier, err := access.NewVerifier(context.Background(), issuers)
		if err != nil {
			logger.Fatal("failed to reach a sign-in issuer", zap.Error(err))
		}
		signIn = verifier
		logger.Info("sign-in enabled", zap.Int("issuers", len(issuers)))
	}
	accessService := access.NewService(database, tenantService)
	server := api.NewServer(api.Deps{
		Tenants:        tenantService,
		Keys:           tenants,
		Access:         accessService,
		SignIn:         signIn,
		Patients:       patients,
		Sources:        ingest.NewStore(database).WithSealer(keys),
		Facts:          facts,
		Records:        mcp.NewTools(facts, patients, ontology),
		Writer:         ingest.NewWriteService(database, facts, ontology).WithSealer(keys),
		Webhooks:       webhook.NewStore(database, keys, cfg.Webhook.AllowPrivate),
		Limiter:        tenant.NewLimiter(database),
		Artifacts:      artifacts,
		Exports:        export.New(database, keys, artifacts, ontology.Version, 24*time.Hour),
		Imports:        export.NewImporter(database, keys, artifacts, tenantService, accessService, 256<<20),
		Erase:          erase.New(database, artifacts, tenantService, cfg.API.DeletionWindow),
		Shares:         share.New(facts).WithLinks(database, artifacts, accessService),
		Inbox:          inbox.New(database, keys),
		Producer:       producer,
		AdminTokens:    cfg.API.AdminTokens,
		MaxUploadBytes: cfg.API.MaxUploadBytes,
	})

	tlsCfg, err := tlsconfig.Server(cfg.API.TLS)
	if err != nil {
		logger.Fatal("invalid API TLS configuration", zap.Error(err))
	}
	httpServer := &http.Server{
		TLSConfig:         tlsCfg,
		Addr:              fmt.Sprintf(":%d", cfg.API.Port),
		Handler:           wake.AfterWrites(server.Handler(), waker, wake.Dispatcher),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			logger.Warn("shutdown incomplete", zap.Error(err))
		}
	}()

	logger.Info("api listening", zap.String("address", httpServer.Addr), zap.Bool("tls", tlsCfg != nil),
		zap.Bool("client_certs_required", tlsCfg != nil && tlsCfg.ClientCAs != nil))
	serve := httpServer.ListenAndServe
	if tlsCfg != nil {
		serve = func() error { return httpServer.ListenAndServeTLS("", "") }
	}
	if err := serve(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Fatal("api server failed", zap.Error(err))
	}
}
