// Command migrate applies forward-only SQL migrations and seeds the canonical
// ontology.
//
//	migrate up                 # apply pending migrations, then seed ontology
//	migrate seed-ontology      # re-seed canonical_tag tables from ontology/tags.json
//	migrate status             # list applied and pending migrations
//	                           # (for databases created with psql before cmd/migrate existed)
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"go.uber.org/zap"

	"encoding/json"
	"github.com/no-emr/platform/internal/backfill"
	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/pkg/config"
	"github.com/no-emr/platform/pkg/db"
	"github.com/no-emr/platform/pkg/logger"
	"github.com/no-emr/platform/pkg/storage"
	"github.com/no-emr/platform/pkg/vault"
)

func main() {
	dir := flag.String("dir", "migrations", "migrations directory")
	tenantID = flag.String("tenant", "", "encrypt-backfill: only this tenant ID (default: all tenants)")
	flag.Parse()

	if os.Getenv("SERVICE_NAME") == "" {
		os.Setenv("SERVICE_NAME", "migrate")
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
	if err := logger.Initialize(environment); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to initialize logger: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = logger.Sync() }()

	if flag.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "usage: migrate [-dir migrations] up|seed-ontology|status|encrypt-backfill|encryption-status")
		os.Exit(2)
	}

	timeout := 5 * time.Minute
	if flag.Arg(0) == "encrypt-backfill" {
		timeout = 6 * time.Hour
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	database, err := db.NewPostgres(cfg.Database)
	if err != nil {
		logger.Fatal("failed to connect to database", zap.Error(err))
	}
	defer database.Close()

	migrations, err := db.LoadMigrationsFromDir(os.DirFS(*dir), ".")
	if err != nil {
		logger.Fatal("failed to load migrations", zap.Error(err))
	}
	migrator := db.NewMigrator(database)

	switch flag.Arg(0) {
	case "up":
		if err := migrator.MigrateUp(ctx, migrations); err != nil {
			logger.Fatal("migration failed", zap.Error(err))
		}
		seedOntology(ctx, database, cfg.Clinical.OntologyPath)
	case "seed-ontology":
		seedOntology(ctx, database, cfg.Clinical.OntologyPath)
	case "status":
		if err := migrator.CreateMigrationsTable(ctx); err != nil {
			logger.Fatal("failed to create migrations table", zap.Error(err))
		}
		applied, err := migrator.GetAppliedMigrations(ctx)
		if err != nil {
			logger.Fatal("failed to read applied migrations", zap.Error(err))
		}
		for _, m := range migrations {
			state := "pending"
			if _, ok := applied[m.Version]; ok {
				state = "applied"
			}
			fmt.Printf("%03d %-40s %s\n", m.Version, m.Name, state)
		}
	case "encrypt-backfill":
		encryptBackfill(ctx, cfg, database)
	case "encryption-status":
		printRemaining(ctx, database)
	default:
		logger.Fatal("unknown command", zap.String("command", flag.Arg(0)))
	}
}

var tenantID *string

// encryptBackfill encrypts data stored in plaintext (needs the vault key)
func encryptBackfill(ctx context.Context, cfg *config.Config, database db.DB) {
	if err := cfg.ValidateVault(); err != nil {
		logger.Fatal("vault configuration", zap.Error(err))
	}
	keys, err := vault.FromConfig(cfg.Vault, database)
	if err != nil {
		logger.Fatal("failed to initialize vault", zap.Error(err))
	}
	defer keys.Close()
	store, err := storage.New(ctx, cfg.Storage)
	if err != nil {
		logger.Fatal("failed to initialize storage", zap.Error(err))
	}
	defer store.Close()

	var report *backfill.Report
	if *tenantID != "" {
		report, err = backfill.RunTenants(ctx, database, keys, store, []string{*tenantID})
	} else {
		report, err = backfill.Run(ctx, database, keys, store)
	}
	if report != nil {
		out, _ := json.MarshalIndent(report, "", "  ")
		fmt.Println(string(out))
	}
	if err != nil {
		logger.Fatal("encryption backfill stopped; fix the cause and run it again (it resumes)", zap.Error(err))
	}
	printRemaining(ctx, database)
}

func printRemaining(ctx context.Context, database db.DB) {
	remaining, err := backfill.Remaining(ctx, database)
	if err != nil {
		logger.Fatal("failed to count plaintext rows", zap.Error(err))
	}
	out, _ := json.MarshalIndent(map[string]interface{}{"plaintext_remaining": remaining}, "", "  ")
	fmt.Println(string(out))
}

func seedOntology(ctx context.Context, database db.DB, path string) {
	o, err := clinical.LoadOntology(path)
	if err != nil {
		logger.Fatal("failed to load ontology", zap.Error(err))
	}
	if err := clinical.SeedOntology(ctx, database, o); err != nil {
		logger.Fatal("failed to seed ontology", zap.Error(err))
	}
	logger.Info("ontology seeded",
		zap.String("version", o.Version),
		zap.Int("tags", len(o.Tags)),
	)
}
