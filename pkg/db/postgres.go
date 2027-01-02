package db

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/no-emr/platform/pkg/config"
	"github.com/no-emr/platform/pkg/logger"
	"go.uber.org/zap"
)

// PostgresDB implements the DB interface using PostgreSQL
type PostgresDB struct {
	db      *sql.DB
	appRole string
}

// NewPostgres creates a new PostgreSQL database connection
func NewPostgres(cfg config.DatabaseConfig) (*PostgresDB, error) {
	src, err := passwordSourceFor(context.Background(), cfg)
	if err != nil {
		return nil, err
	}
	return newPostgres(cfg, src)
}

func newPostgres(cfg config.DatabaseConfig, src passwordSource) (*PostgresDB, error) {
	// Open database connection
	connConfig, err := pgx.ParseConfig(cfg.DSN)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}
	opts := []stdlib.OptionOpenDB{stdlib.OptionAfterConnect(scanTimesInUTC)}
	if src != nil {
		before, err := withPasswordSource(connConfig, src)
		if err != nil {
			return nil, err
		}
		opts = append(opts, stdlib.OptionBeforeConnect(before))
	}
	db := stdlib.OpenDB(*connConfig, opts...)

	// Configure connection pool
	db.SetMaxOpenConns(cfg.MaxOpenConns)
	db.SetMaxIdleConns(cfg.MaxIdleConns)
	db.SetConnMaxLifetime(cfg.ConnMaxLifetime)
	db.SetConnMaxIdleTime(cfg.ConnMaxIdleTime)

	// Test connection
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	logger.Info("postgresql connection established",
		zap.String("auth", authName(cfg.Auth)),
		zap.Int("max_open_conns", cfg.MaxOpenConns),
		zap.Int("max_idle_conns", cfg.MaxIdleConns),
	)

	return &PostgresDB{
		db:      db,
		appRole: cfg.AppRole,
	}, nil
}

func authName(a string) string {
	if a == "" {
		return AuthPassword
	}
	return a
}

// scanTimesInUTC returns timestamptz values in UTC, not in the server's
// local zone, so a date stated as 2026-03-14 reads back as that day
func scanTimesInUTC(_ context.Context, conn *pgx.Conn) error {
	conn.TypeMap().RegisterType(&pgtype.Type{Name: "timestamptz", OID: pgtype.TimestamptzOID,
		Codec: &pgtype.TimestamptzCodec{ScanLocation: time.UTC}})
	return nil
}

// Query executes a query that returns rows
func (p *PostgresDB) Query(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error) {
	rows, err := p.db.QueryContext(ctx, query, args...)
	if err != nil {
		logger.ErrorCtx(ctx, "query failed",
			zap.String("query", query),
			zap.Error(err),
		)
		return nil, fmt.Errorf("query failed: %w", err)
	}
	return rows, nil
}

// QueryRow executes a query that returns at most one row
func (p *PostgresDB) QueryRow(ctx context.Context, query string, args ...interface{}) *sql.Row {
	return p.db.QueryRowContext(ctx, query, args...)
}

// Exec executes a query that doesn't return rows
func (p *PostgresDB) Exec(ctx context.Context, query string, args ...interface{}) (sql.Result, error) {
	result, err := p.db.ExecContext(ctx, query, args...)
	if err != nil {
		logger.ErrorCtx(ctx, "exec failed",
			zap.String("query", query),
			zap.Error(err),
		)
		return nil, fmt.Errorf("exec failed: %w", err)
	}
	return result, nil
}

// Begin starts a new transaction
func (p *PostgresDB) Begin(ctx context.Context) (Tx, error) {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	return &PostgresTx{tx: tx}, nil
}

// Ping verifies the database connection is alive
func (p *PostgresDB) Ping(ctx context.Context) error {
	return p.db.PingContext(ctx)
}

// Close closes the database connection
func (p *PostgresDB) Close() error {
	return p.db.Close()
}

// Stats returns database statistics
func (p *PostgresDB) Stats() sql.DBStats {
	return p.db.Stats()
}

// WithTenant runs fn in a tenant-scoped transaction using the configured application role
func (p *PostgresDB) WithTenant(ctx context.Context, tenantID string, fn func(tx Tx) error) error {
	return WithTenant(ctx, p, p.appRole, tenantID, fn)
}

// WithPrincipal runs fn with only the principal's own grants visible
func (p *PostgresDB) WithPrincipal(ctx context.Context, principalID string, fn func(tx Tx) error) error {
	return WithPrincipal(ctx, p, p.appRole, principalID, fn)
}

// WithClaimToken runs fn with only the claim invitation of tokenHash visible
func (p *PostgresDB) WithClaimToken(ctx context.Context, tokenHash string, fn func(tx Tx) error) error {
	return WithClaimToken(ctx, p, p.appRole, tokenHash, fn)
}

// WithShare runs fn with only the share shareID visible
func (p *PostgresDB) WithShare(ctx context.Context, shareID string, fn func(tx Tx) error) error {
	return WithShare(ctx, p, p.appRole, shareID, fn)
}

// GetDB returns the underlying sql.DB
// Use with caution - prefer using the DB interface methods
func (p *PostgresDB) GetDB() *sql.DB {
	return p.db
}

// PostgresTx implements the Tx interface for PostgreSQL transactions
type PostgresTx struct {
	tx *sql.Tx
}

// Query executes a query within the transaction
func (t *PostgresTx) Query(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error) {
	rows, err := t.tx.QueryContext(ctx, query, args...)
	if err != nil {
		logger.ErrorCtx(ctx, "transaction query failed",
			zap.String("query", query),
			zap.Error(err),
		)
		return nil, fmt.Errorf("transaction query failed: %w", err)
	}
	return rows, nil
}

// QueryRow executes a query that returns at most one row within the transaction
func (t *PostgresTx) QueryRow(ctx context.Context, query string, args ...interface{}) *sql.Row {
	return t.tx.QueryRowContext(ctx, query, args...)
}

// Exec executes a query within the transaction
func (t *PostgresTx) Exec(ctx context.Context, query string, args ...interface{}) (sql.Result, error) {
	result, err := t.tx.ExecContext(ctx, query, args...)
	if err != nil {
		logger.ErrorCtx(ctx, "transaction exec failed",
			zap.String("query", query),
			zap.Error(err),
		)
		return nil, fmt.Errorf("transaction exec failed: %w", err)
	}
	return result, nil
}

// Commit commits the transaction
func (t *PostgresTx) Commit() error {
	return t.tx.Commit()
}

// Rollback rolls back the transaction
func (t *PostgresTx) Rollback() error {
	return t.tx.Rollback()
}
