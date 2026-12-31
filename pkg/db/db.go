package db

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
)

// DB is the interface for database operations
type DB interface {
	// Query executes a query that returns rows
	Query(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error)

	// QueryRow executes a query that returns at most one row
	QueryRow(ctx context.Context, query string, args ...interface{}) *sql.Row

	// Exec executes a query that doesn't return rows
	Exec(ctx context.Context, query string, args ...interface{}) (sql.Result, error)

	// Begin starts a new transaction
	Begin(ctx context.Context) (Tx, error)

	// Ping verifies the database connection is alive
	Ping(ctx context.Context) error

	// Close closes the database connection
	Close() error

	// Stats returns database statistics
	Stats() sql.DBStats

	// WithTenant runs fn in a transaction scoped to tenantID so that Row-Level
	// Security applies (see the package-level WithTenant)
	WithTenant(ctx context.Context, tenantID string, fn func(tx Tx) error) error

	// WithPrincipal runs fn as the application role with app.principal_id set and
	// no tenant: row-level security then shows only that principal's grants
	WithPrincipal(ctx context.Context, principalID string, fn func(tx Tx) error) error

	// WithClaimToken runs fn as the application role with app.claim_token_hash set
	// and no tenant: only the claim invitation with that token hash is visible
	WithClaimToken(ctx context.Context, tokenHash string, fn func(tx Tx) error) error

	// WithShare runs fn as the application role with app.share_id set and no
	// tenant: only that share and its failed attempts are visible
	WithShare(ctx context.Context, shareID string, fn func(tx Tx) error) error
}

// Tx is the interface for database transactions
type Tx interface {
	// Query executes a query within the transaction
	Query(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error)

	// QueryRow executes a query that returns at most one row within the transaction
	QueryRow(ctx context.Context, query string, args ...interface{}) *sql.Row

	// Exec executes a query within the transaction
	Exec(ctx context.Context, query string, args ...interface{}) (sql.Result, error)

	// Commit commits the transaction
	Commit() error

	// Rollback rolls back the transaction
	Rollback() error
}

// Scanner is the interface for scanning database rows
type Scanner interface {
	Scan(dest ...interface{}) error
}

// appRolePattern restricts role names interpolated into SET ROLE
var appRolePattern = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

// WithTenant runs fn in a transaction that is scoped to tenantID:
//
//	SET LOCAL ROLE <appRole>                        -- a role without BYPASSRLS
//	SELECT set_config('app.tenant_id', $1, true)    -- read by the tenant_isolation_policy
//
// Both settings are transaction-local, so pooled connections never leak a tenant.
// An empty appRole skips SET ROLE (use when the service already connects as a non-owner role).
func WithTenant(ctx context.Context, db DB, appRole, tenantID string, fn func(tx Tx) error) error {
	return withSetting(ctx, db, appRole, "app.tenant_id", tenantID, fn)
}

// WithPrincipal is WithTenant for app.principal_id, with no tenant set
func WithPrincipal(ctx context.Context, db DB, appRole, principalID string, fn func(tx Tx) error) error {
	return withSetting(ctx, db, appRole, "app.principal_id", principalID, fn)
}

// WithClaimToken is WithTenant for app.claim_token_hash, with no tenant set
func WithClaimToken(ctx context.Context, db DB, appRole, tokenHash string, fn func(tx Tx) error) error {
	return withSetting(ctx, db, appRole, "app.claim_token_hash", tokenHash, fn)
}

// WithShare is WithTenant for app.share_id, with no tenant set
func WithShare(ctx context.Context, db DB, appRole, shareID string, fn func(tx Tx) error) error {
	return withSetting(ctx, db, appRole, "app.share_id", shareID, fn)
}

// noTenant is set as app.tenant_id when a transaction has no tenant
const noTenant = "00000000-0000-0000-0000-000000000000"

// withSetting runs fn as appRole with one transaction-local setting that a
// row-level security policy reads
func withSetting(ctx context.Context, db DB, appRole, name, value string, fn func(tx Tx) error) error {
	if value == "" {
		return fmt.Errorf("%s is required", name)
	}
	if appRole != "" && !appRolePattern.MatchString(appRole) {
		return fmt.Errorf("invalid application role name %q", appRole)
	}
	return WithTransaction(ctx, db, func(tx Tx) error {
		if appRole != "" {
			if _, err := tx.Exec(ctx, "SET LOCAL ROLE "+appRole); err != nil {
				return fmt.Errorf("set application role: %w", err)
			}
		}
		if _, err := tx.Exec(ctx, "SELECT set_config($1, $2, true)", name, value); err != nil {
			return fmt.Errorf("set %s: %w", name, err)
		}
		// Once a connection has set app.tenant_id, it reads as '' (not NULL)
		// outside that transaction, and the tenant policies' ::UUID cast fails.
		// Without a tenant, use the nil UUID: it matches no organization.
		if name != "app.tenant_id" {
			if _, err := tx.Exec(ctx, "SELECT set_config($1, $2, true)", "app.tenant_id", noTenant); err != nil {
				return fmt.Errorf("clear tenant: %w", err)
			}
		}
		return fn(tx)
	})
}

// WithTransaction executes a function within a database transaction
// If the function returns an error, the transaction is rolled back
// Otherwise, the transaction is committed
func WithTransaction(ctx context.Context, db DB, fn func(tx Tx) error) error {
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}

	// Always rollback on panic or error
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p) // Re-throw panic after rollback
		}
	}()

	// Execute function
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}

	// Commit transaction
	return tx.Commit()
}
