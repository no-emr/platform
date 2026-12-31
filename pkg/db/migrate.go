package db

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/no-emr/platform/pkg/logger"
	"go.uber.org/zap"
)

// Migration represents a database migration
type Migration struct {
	Version   int
	Name      string
	Up        string
	AppliedAt *time.Time
}

// Migrator handles database migrations
type Migrator struct {
	db DB
}

// migrationsTable records the NoEMR platform's applied migrations
const migrationsTable = "schema_migrations"

// NewMigrator creates a new migrator
func NewMigrator(db DB) *Migrator {
	return &Migrator{db: db}
}

// CreateMigrationsTable creates the migrations tracking table
func (m *Migrator) CreateMigrationsTable(ctx context.Context) error {
	query := `
		CREATE TABLE IF NOT EXISTS ` + migrationsTable + ` (
			version INTEGER PRIMARY KEY,
			name VARCHAR(255) NOT NULL,
			applied_at TIMESTAMP NOT NULL DEFAULT NOW()
		)
	`

	_, err := m.db.Exec(ctx, query)
	if err != nil {
		return fmt.Errorf("failed to create migrations table: %w", err)
	}

	logger.Info("migrations table created or already exists")
	return nil
}

// GetAppliedMigrations returns the applied migrations, version to name
func (m *Migrator) GetAppliedMigrations(ctx context.Context) (map[int]string, error) {
	query := "SELECT version, name FROM " + migrationsTable + " ORDER BY version"
	rows, err := m.db.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to get applied migrations: %w", err)
	}
	defer rows.Close()

	applied := make(map[int]string)
	for rows.Next() {
		var version int
		var name string
		if err := rows.Scan(&version, &name); err != nil {
			return nil, fmt.Errorf("failed to scan migration version: %w", err)
		}
		applied[version] = name
	}

	return applied, nil
}

// ApplyMigration applies a single migration
func (m *Migrator) ApplyMigration(ctx context.Context, migration *Migration) error {
	logger.Info("applying migration",
		zap.Int("version", migration.Version),
		zap.String("name", migration.Name),
	)

	// Start transaction
	err := WithTransaction(ctx, m.db, func(tx Tx) error {
		// Execute migration
		_, err := tx.Exec(ctx, migration.Up)
		if err != nil {
			return fmt.Errorf("failed to execute migration: %w", err)
		}

		// Record migration
		query := `
			INSERT INTO ` + migrationsTable + ` (version, name, applied_at)
			VALUES ($1, $2, $3)
		`
		_, err = tx.Exec(ctx, query, migration.Version, migration.Name, time.Now())
		if err != nil {
			return fmt.Errorf("failed to record migration: %w", err)
		}

		return nil
	})

	if err != nil {
		logger.Error("migration failed",
			zap.Int("version", migration.Version),
			zap.String("name", migration.Name),
			zap.Error(err),
		)
		return err
	}

	logger.Info("migration applied successfully",
		zap.Int("version", migration.Version),
		zap.String("name", migration.Name),
	)

	return nil
}

// checkHistory refuses a database whose applied migrations are not these files:
// skipping by version number alone would leave it with another schema.
func checkHistory(applied map[int]string, migrations []*Migration) error {
	for _, m := range migrations {
		if name, ok := applied[m.Version]; ok && name != m.Name {
			return fmt.Errorf("migration %03d was applied as %q but the file is %q: this database was built from other migration files", m.Version, name, m.Name)
		}
	}
	return nil
}

// MigrateUp applies all pending migrations
func (m *Migrator) MigrateUp(ctx context.Context, migrations []*Migration) error {
	// Ensure migrations table exists
	if err := m.CreateMigrationsTable(ctx); err != nil {
		return err
	}

	// Get applied migrations
	applied, err := m.GetAppliedMigrations(ctx)
	if err != nil {
		return err
	}

	if err := checkHistory(applied, migrations); err != nil {
		return err
	}

	// Sort migrations by version
	sort.Slice(migrations, func(i, j int) bool {
		return migrations[i].Version < migrations[j].Version
	})

	// Apply pending migrations
	appliedCount := 0
	for _, migration := range migrations {
		if _, ok := applied[migration.Version]; ok {
			logger.Debug("migration already applied, skipping",
				zap.Int("version", migration.Version),
				zap.String("name", migration.Name),
			)
			continue
		}

		if err := m.ApplyMigration(ctx, migration); err != nil {
			return fmt.Errorf("failed to apply migration %d: %w", migration.Version, err)
		}

		appliedCount++
	}

	if appliedCount == 0 {
		logger.Info("no pending migrations to apply")
	} else {
		logger.Info("migrations applied successfully",
			zap.Int("count", appliedCount),
		)
	}

	return nil
}

// LoadMigrationsFromDir loads migrations from a directory. Files are named
// NNN_name.sql; the whole file is applied (migrations are forward-only).
func LoadMigrationsFromDir(migrationFS fs.FS, dirPath string) ([]*Migration, error) {
	migrations := make(map[int]*Migration)

	// Walk through migration files
	err := fs.WalkDir(migrationFS, dirPath, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() {
			return nil
		}

		// Parse migration file name
		filename := filepath.Base(path)
		if !strings.HasSuffix(filename, ".sql") {
			return nil
		}

		// Extract version and name
		parts := strings.SplitN(filename, "_", 2)
		if len(parts) < 2 {
			return nil
		}

		version, convErr := strconv.Atoi(parts[0])
		if convErr != nil {
			return nil
		}

		name := strings.TrimSuffix(parts[1], ".sql")

		// Read file content
		content, err := fs.ReadFile(migrationFS, path)
		if err != nil {
			return fmt.Errorf("failed to read migration file %s: %w", path, err)
		}

		if _, exists := migrations[version]; exists {
			return fmt.Errorf("duplicate migration version %d", version)
		}
		migrations[version] = &Migration{Version: version, Name: name, Up: string(content)}

		return nil
	})

	if err != nil {
		return nil, fmt.Errorf("failed to load migrations: %w", err)
	}

	// Convert map to slice
	result := make([]*Migration, 0, len(migrations))
	for _, migration := range migrations {
		result = append(result, migration)
	}

	// Sort by version
	sort.Slice(result, func(i, j int) bool {
		return result[i].Version < result[j].Version
	})

	return result, nil
}
