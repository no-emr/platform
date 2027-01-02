//go:build integration

package db

import (
	"context"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/no-emr/platform/pkg/config"
)

// TestPasswordSourceConnects signs in the way IAM sign-in does: no password
// in the URL, one supplied per connection, over TLS. Needs a TLS server
// (scripts/test-db-roles.sh).
func TestPasswordSourceConnects(t *testing.T) {
	dsn := os.Getenv("NOEMR_TEST_DATABASE_URL")
	u, err := url.Parse(dsn)
	if dsn == "" || err != nil || u.Query().Get("sslmode") != "require" {
		t.Skip("needs NOEMR_TEST_DATABASE_URL with sslmode=require")
	}
	password, _ := u.User.Password()
	u.User = url.User(u.User.Username())
	d, err := newPostgres(config.DatabaseConfig{DSN: u.String(), MaxOpenConns: 2, ConnMaxLifetime: time.Minute}, fixedPassword(password))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var ssl bool
	if err := d.QueryRow(context.Background(), `SELECT ssl FROM pg_stat_ssl WHERE pid = pg_backend_pid()`).Scan(&ssl); err != nil || !ssl {
		t.Fatalf("ssl = %v, %v", ssl, err)
	}
	if _, err := newPostgres(config.DatabaseConfig{DSN: u.String(), MaxOpenConns: 1}, fixedPassword("wrong")); err == nil {
		t.Error("a wrong token signed in")
	}
}
