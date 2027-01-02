// Command mcp-server serves the NoEMR clinical MCP tools.
//
//	mcp-server --stdio     # stdio transport; tenant from MCP_TENANT_ID, scopes from MCP_STDIO_SCOPES
//	mcp-server             # Streamable HTTP on MCP_PORT; tenant and scopes from the bearer token
//	                       # (tenant API keys, or MCP_TOKENS static entries)
//	mcp-server hash-token <token>   # print the sha256 to put in MCP_TOKENS
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.uber.org/zap"

	"github.com/no-emr/platform/internal/access"
	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/ingest"
	noemrmcp "github.com/no-emr/platform/internal/mcp"
	"github.com/no-emr/platform/internal/tenant"
	"github.com/no-emr/platform/pkg/config"
	"github.com/no-emr/platform/pkg/db"
	"github.com/no-emr/platform/pkg/logger"
	"github.com/no-emr/platform/pkg/tlsconfig"
	"github.com/no-emr/platform/pkg/vault"
	"github.com/no-emr/platform/pkg/wake"
)

const version = "0.2.0"

func main() {
	stdio := flag.Bool("stdio", false, "serve over stdio instead of HTTP")
	flag.Parse()

	if flag.Arg(0) == "hash-token" && flag.NArg() == 2 {
		fmt.Println(noemrmcp.HashToken(flag.Arg(1)))
		return
	}

	if os.Getenv("SERVICE_NAME") == "" {
		os.Setenv("SERVICE_NAME", "mcp-server")
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to load configuration: %v\n", err)
		os.Exit(1)
	}

	environment := "production"
	if cfg.IsDevelopment() {
		environment = "development"
	}
	// stdout carries the MCP protocol on stdio; the logger writes to stderr
	if err := logger.Initialize(environment); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to initialize logger: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = logger.Sync() }()

	ontology, err := clinical.LoadOntology(cfg.Clinical.OntologyPath)
	if err != nil {
		logger.Fatal("failed to load ontology", zap.Error(err))
	}

	database, err := db.NewPostgres(cfg.Database)
	if err != nil {
		logger.Fatal("failed to connect to database", zap.Error(err))
	}
	defer database.Close()

	keys, err := vault.FromConfig(cfg.Vault, database)
	if err != nil {
		logger.Fatal("failed to initialize vault", zap.Error(err))
	}
	defer keys.Close()

	facts := clinical.NewPostgresFactStore(database, keys)
	tools := noemrmcp.NewTools(facts, clinical.NewPatientResolver(database).WithSealer(keys), ontology).
		WithWriter(ingest.NewWriteService(database, facts, ontology).WithSealer(keys)).
		WithLimiter(tenant.NewLimiter(database))
	authz := access.NewService(database, nil)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if *stdio {
		if cfg.MCP.StdioTenant == "" {
			logger.Fatal("MCP_TENANT_ID is required for --stdio")
		}
		scopes, err := tenant.NormalizeScopes(cfg.MCP.StdioScopes)
		if err != nil {
			logger.Fatal("invalid MCP_STDIO_SCOPES", zap.Error(err))
		}
		server := noemrmcp.NewServer(tools, noemrmcp.FixedSession(cfg.MCP.StdioTenant, scopes), authz, version)
		logger.Info("mcp server running on stdio", zap.String("tenant_id", cfg.MCP.StdioTenant), zap.Strings("scopes", scopes))
		if err := server.Run(ctx, &mcp.StdioTransport{}); err != nil && !errors.Is(err, context.Canceled) {
			logger.Fatal("mcp stdio server failed", zap.Error(err))
		}
		return
	}

	// People and apps sign in with the same OpenID Connect issuers as the API;
	// their grants decide, exactly as over REST
	var signIn *noemrmcp.SignIn
	var issuerURLs []string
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
		v, err := access.NewVerifier(ctx, issuers)
		if err != nil {
			logger.Fatal("sign-in issuers unavailable", zap.Error(err))
		}
		signIn = &noemrmcp.SignIn{Verifier: v, Principals: authz}
		for _, is := range issuers {
			issuerURLs = append(issuerURLs, is.URL)
		}
	}
	verifier, err := noemrmcp.NewTokenVerifier(cfg.MCP.Tokens, tenant.NewStore(database), signIn)
	if err != nil {
		logger.Fatal("invalid MCP token configuration", zap.Error(err))
	}
	server := noemrmcp.NewServer(tools, noemrmcp.TokenSession(), authz, version)
	mcpHandler := noemrmcp.HTTPHandler(server)

	mux := http.NewServeMux()
	var bearer *auth.RequireBearerTokenOptions
	if signIn != nil && cfg.MCP.PublicURL != "" {
		// Where MCP clients learn which issuers to sign people in with
		metadataPath := "/.well-known/oauth-protected-resource"
		meta := auth.ProtectedResourceMetadataHandler(noemrmcp.ResourceMetadata(cfg.MCP.PublicURL, issuerURLs))
		mux.Handle(metadataPath, meta)
		mux.Handle(metadataPath+"/mcp", meta)
		bearer = &auth.RequireBearerTokenOptions{ResourceMetadataURL: strings.TrimSuffix(strings.TrimSuffix(cfg.MCP.PublicURL, "/"), "/mcp") + metadataPath + "/mcp"}
	} else if signIn != nil {
		logger.Warn("NOEMR_MCP_PUBLIC_URL is not set: sign-in works, but MCP clients cannot discover the issuers")
	}
	mux.Handle("/mcp", auth.RequireBearerToken(verifier, bearer)(mcpHandler))
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		if err := database.Ping(r.Context()); err != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok"))
	})

	tlsCfg, err := tlsconfig.Server(cfg.MCP.TLS)
	if err != nil {
		logger.Fatal("invalid MCP TLS configuration", zap.Error(err))
	}
	// A tool call that writes records events: wake the dispatcher (drain mode)
	waker, err := wake.New(context.Background(), cfg.Wake)
	if err != nil {
		logger.Fatal("failed to initialize waking", zap.Error(err))
	}
	httpServer := &http.Server{
		TLSConfig:         tlsCfg,
		Addr:              fmt.Sprintf(":%d", cfg.MCP.Port),
		Handler:           wake.AfterWrites(mux, waker, wake.Dispatcher),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			logger.Warn("shutdown incomplete", zap.Error(err))
		}
	}()

	logger.Info("mcp server listening", zap.String("address", httpServer.Addr), zap.Int("tokens", len(cfg.MCP.Tokens)),
		zap.Bool("tls", tlsCfg != nil))
	serve := httpServer.ListenAndServe
	if tlsCfg != nil {
		serve = func() error { return httpServer.ListenAndServeTLS("", "") }
	}
	if err := serve(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Fatal("mcp http server failed", zap.Error(err))
	}
}
