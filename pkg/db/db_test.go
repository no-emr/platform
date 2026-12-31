package db

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"testing/fstest"
)

// MockDB is a mock implementation of the DB interface for testing
type MockDB struct {
	QueryFunc      func(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error)
	QueryRowFunc   func(ctx context.Context, query string, args ...interface{}) *sql.Row
	ExecFunc       func(ctx context.Context, query string, args ...interface{}) (sql.Result, error)
	BeginFunc      func(ctx context.Context) (Tx, error)
	PingFunc       func(ctx context.Context) error
	CloseFunc      func() error
	StatsFunc      func() sql.DBStats
	WithTenantFunc func(ctx context.Context, tenantID string, fn func(tx Tx) error) error
}

func (m *MockDB) Query(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error) {
	if m.QueryFunc != nil {
		return m.QueryFunc(ctx, query, args...)
	}
	return nil, nil
}

func (m *MockDB) QueryRow(ctx context.Context, query string, args ...interface{}) *sql.Row {
	if m.QueryRowFunc != nil {
		return m.QueryRowFunc(ctx, query, args...)
	}
	return nil
}

func (m *MockDB) Exec(ctx context.Context, query string, args ...interface{}) (sql.Result, error) {
	if m.ExecFunc != nil {
		return m.ExecFunc(ctx, query, args...)
	}
	return nil, nil
}

func (m *MockDB) Begin(ctx context.Context) (Tx, error) {
	if m.BeginFunc != nil {
		return m.BeginFunc(ctx)
	}
	return &MockTx{}, nil
}

func (m *MockDB) Ping(ctx context.Context) error {
	if m.PingFunc != nil {
		return m.PingFunc(ctx)
	}
	return nil
}

func (m *MockDB) Close() error {
	if m.CloseFunc != nil {
		return m.CloseFunc()
	}
	return nil
}

func (m *MockDB) Stats() sql.DBStats {
	if m.StatsFunc != nil {
		return m.StatsFunc()
	}
	return sql.DBStats{}
}

func (m *MockDB) WithTenant(ctx context.Context, tenantID string, fn func(tx Tx) error) error {
	if m.WithTenantFunc != nil {
		return m.WithTenantFunc(ctx, tenantID, fn)
	}
	return WithTenant(ctx, m, "noemr_app", tenantID, fn)
}

func (m *MockDB) WithPrincipal(ctx context.Context, principalID string, fn func(tx Tx) error) error {
	return WithPrincipal(ctx, m, "noemr_app", principalID, fn)
}

func (m *MockDB) WithClaimToken(ctx context.Context, tokenHash string, fn func(tx Tx) error) error {
	return WithClaimToken(ctx, m, "noemr_app", tokenHash, fn)
}

func (m *MockDB) WithShare(ctx context.Context, shareID string, fn func(tx Tx) error) error {
	return WithShare(ctx, m, "noemr_app", shareID, fn)
}

// MockTx is a mock implementation of the Tx interface for testing
type MockTx struct {
	QueryFunc    func(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error)
	QueryRowFunc func(ctx context.Context, query string, args ...interface{}) *sql.Row
	ExecFunc     func(ctx context.Context, query string, args ...interface{}) (sql.Result, error)
	CommitFunc   func() error
	RollbackFunc func() error
	committed    bool
	rolledBack   bool
}

func (m *MockTx) Query(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error) {
	if m.QueryFunc != nil {
		return m.QueryFunc(ctx, query, args...)
	}
	return nil, nil
}

func (m *MockTx) QueryRow(ctx context.Context, query string, args ...interface{}) *sql.Row {
	if m.QueryRowFunc != nil {
		return m.QueryRowFunc(ctx, query, args...)
	}
	return nil
}

func (m *MockTx) Exec(ctx context.Context, query string, args ...interface{}) (sql.Result, error) {
	if m.ExecFunc != nil {
		return m.ExecFunc(ctx, query, args...)
	}
	return nil, nil
}

func (m *MockTx) Commit() error {
	m.committed = true
	if m.CommitFunc != nil {
		return m.CommitFunc()
	}
	return nil
}

func (m *MockTx) Rollback() error {
	m.rolledBack = true
	if m.RollbackFunc != nil {
		return m.RollbackFunc()
	}
	return nil
}

func TestWithTransaction_Success(t *testing.T) {
	mockTx := &MockTx{}
	mockDB := &MockDB{
		BeginFunc: func(ctx context.Context) (Tx, error) {
			return mockTx, nil
		},
	}

	ctx := context.Background()
	executed := false

	err := WithTransaction(ctx, mockDB, func(tx Tx) error {
		executed = true
		return nil
	})

	if err != nil {
		t.Errorf("WithTransaction() error = %v, want nil", err)
	}

	if !executed {
		t.Error("Transaction function was not executed")
	}

	if !mockTx.committed {
		t.Error("Transaction was not committed")
	}

	if mockTx.rolledBack {
		t.Error("Transaction should not be rolled back on success")
	}
}

func TestWithTransaction_Error(t *testing.T) {
	mockTx := &MockTx{}
	mockDB := &MockDB{
		BeginFunc: func(ctx context.Context) (Tx, error) {
			return mockTx, nil
		},
	}

	ctx := context.Background()
	testErr := errors.New("test error")

	err := WithTransaction(ctx, mockDB, func(tx Tx) error {
		return testErr
	})

	if err != testErr {
		t.Errorf("WithTransaction() error = %v, want %v", err, testErr)
	}

	if mockTx.committed {
		t.Error("Transaction should not be committed on error")
	}

	if !mockTx.rolledBack {
		t.Error("Transaction was not rolled back")
	}
}

func TestWithTransaction_BeginError(t *testing.T) {
	testErr := errors.New("begin error")
	mockDB := &MockDB{
		BeginFunc: func(ctx context.Context) (Tx, error) {
			return nil, testErr
		},
	}

	ctx := context.Background()

	err := WithTransaction(ctx, mockDB, func(tx Tx) error {
		t.Error("Function should not be called when Begin fails")
		return nil
	})

	if err != testErr {
		t.Errorf("WithTransaction() error = %v, want %v", err, testErr)
	}
}

func TestWithTransaction_Panic(t *testing.T) {
	mockTx := &MockTx{}
	mockDB := &MockDB{
		BeginFunc: func(ctx context.Context) (Tx, error) {
			return mockTx, nil
		},
	}

	ctx := context.Background()

	defer func() {
		if r := recover(); r == nil {
			t.Error("Expected panic to be re-thrown")
		}

		if !mockTx.rolledBack {
			t.Error("Transaction was not rolled back on panic")
		}

		if mockTx.committed {
			t.Error("Transaction should not be committed on panic")
		}
	}()

	_ = WithTransaction(ctx, mockDB, func(tx Tx) error {
		panic("test panic")
	})
}

func TestMockDB_Interface(t *testing.T) {
	// Verify MockDB implements DB interface
	var _ DB = (*MockDB)(nil)
}

func TestMockTx_Interface(t *testing.T) {
	// Verify MockTx implements Tx interface
	var _ Tx = (*MockTx)(nil)
}

func TestMockDB_Methods(t *testing.T) {
	ctx := context.Background()

	t.Run("Ping", func(t *testing.T) {
		called := false
		mockDB := &MockDB{
			PingFunc: func(ctx context.Context) error {
				called = true
				return nil
			},
		}

		err := mockDB.Ping(ctx)
		if err != nil {
			t.Errorf("Ping() error = %v", err)
		}
		if !called {
			t.Error("PingFunc was not called")
		}
	})

	t.Run("Close", func(t *testing.T) {
		called := false
		mockDB := &MockDB{
			CloseFunc: func() error {
				called = true
				return nil
			},
		}

		err := mockDB.Close()
		if err != nil {
			t.Errorf("Close() error = %v", err)
		}
		if !called {
			t.Error("CloseFunc was not called")
		}
	})

	t.Run("Stats", func(t *testing.T) {
		mockDB := &MockDB{
			StatsFunc: func() sql.DBStats {
				return sql.DBStats{
					MaxOpenConnections: 10,
				}
			},
		}

		stats := mockDB.Stats()
		if stats.MaxOpenConnections != 10 {
			t.Errorf("Stats().MaxOpenConnections = %v, want 10", stats.MaxOpenConnections)
		}
	})
}

func TestWithTenant_SetsRoleAndTenantInTransaction(t *testing.T) {
	ctx := context.Background()
	var statements []string
	var tenantArg interface{}
	tx := &MockTx{
		ExecFunc: func(ctx context.Context, query string, args ...interface{}) (sql.Result, error) {
			statements = append(statements, query)
			if len(args) == 2 && args[0] == "app.tenant_id" {
				tenantArg = args[1]
			}
			return nil, nil
		},
	}
	mockDB := &MockDB{BeginFunc: func(ctx context.Context) (Tx, error) { return tx, nil }}

	called := false
	err := WithTenant(ctx, mockDB, "noemr_app", "tenant-123", func(Tx) error {
		called = true
		return nil
	})
	if err != nil {
		t.Fatalf("WithTenant() error = %v", err)
	}
	if !called || !tx.committed {
		t.Errorf("fn called = %v, committed = %v", called, tx.committed)
	}
	if len(statements) != 2 || statements[0] != "SET LOCAL ROLE noemr_app" {
		t.Errorf("statements = %v", statements)
	}
	if tenantArg != "tenant-123" {
		t.Errorf("tenant arg = %v", tenantArg)
	}
}

func TestWithPrincipal_SetsOnlyThePrincipal(t *testing.T) {
	ctx := context.Background()
	var settings []interface{}
	tx := &MockTx{ExecFunc: func(_ context.Context, query string, args ...interface{}) (sql.Result, error) {
		settings = append(settings, args...)
		return nil, nil
	}}
	mockDB := &MockDB{BeginFunc: func(context.Context) (Tx, error) { return tx, nil }}
	if err := mockDB.WithPrincipal(ctx, "p-1", func(Tx) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if len(settings) != 4 || settings[0] != "app.principal_id" || settings[1] != "p-1" ||
		settings[2] != "app.tenant_id" || settings[3] != noTenant {
		t.Errorf("settings = %v", settings)
	}
	if err := mockDB.WithClaimToken(ctx, "", func(Tx) error { return nil }); err == nil {
		t.Error("WithClaimToken() should require a token hash")
	}
}

func TestWithTenant_Validation(t *testing.T) {
	ctx := context.Background()
	mockDB := &MockDB{}
	if err := WithTenant(ctx, mockDB, "noemr_app", "", func(Tx) error { return nil }); err == nil {
		t.Error("WithTenant() should require a tenant id")
	}
	if err := WithTenant(ctx, mockDB, "bad role; drop", "t", func(Tx) error { return nil }); err == nil {
		t.Error("WithTenant() should reject unsafe role names")
	}
}

func TestLoadMigrationsFromDir(t *testing.T) {
	fsys := fstest.MapFS{
		"migrations/001_create_a.sql": {Data: []byte("CREATE TABLE a();")},
		"migrations/002_create_b.sql": {Data: []byte("CREATE TABLE b();")},
		"migrations/README.md":        {Data: []byte("docs")},
	}
	migrations, err := LoadMigrationsFromDir(fsys, "migrations")
	if err != nil {
		t.Fatalf("LoadMigrationsFromDir() error = %v", err)
	}
	if len(migrations) != 2 {
		t.Fatalf("got %d migrations, want 2", len(migrations))
	}
	if migrations[0].Version != 1 || migrations[0].Name != "create_a" || migrations[0].Up == "" {
		t.Errorf("migration 1 = %+v", migrations[0])
	}
	if migrations[1].Version != 2 || migrations[1].Name != "create_b" || migrations[1].Up != "CREATE TABLE b();" {
		t.Errorf("migration 2 = %+v", migrations[1])
	}

	fsys["migrations/002_again.sql"] = &fstest.MapFile{Data: []byte("SELECT 1;")}
	if _, err := LoadMigrationsFromDir(fsys, "migrations"); err == nil {
		t.Error("duplicate migration version accepted")
	}
}

func TestCheckHistory(t *testing.T) {
	files := []*Migration{{Version: 1, Name: "create_a"}, {Version: 2, Name: "create_b"}}
	if err := checkHistory(map[int]string{1: "create_a"}, files); err != nil {
		t.Errorf("matching history refused: %v", err)
	}
	if err := checkHistory(map[int]string{1: "something_else"}, files); err == nil {
		t.Error("database built from other migration files accepted")
	}
}
