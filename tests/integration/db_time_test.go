//go:build integration

package integration

import (
	"context"
	"testing"
	"time"
)

// TestTimesReadInUTC: a stated date stored as midnight UTC reads back as that
// day, whatever the server's local zone
func TestTimesReadInUTC(t *testing.T) {
	e := setup(t)
	local := time.Local
	time.Local = time.FixedZone("UTC-7", -7*3600)
	t.Cleanup(func() { time.Local = local })

	tx, err := e.db.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	var ts time.Time
	if err := tx.QueryRow(context.Background(), `SELECT timestamptz '2026-03-14T00:00:00Z'`).Scan(&ts); err != nil {
		t.Fatal(err)
	}
	if ts.Location() != time.UTC || ts.Format(time.DateOnly) != "2026-03-14" {
		t.Errorf("scanned %s, want 2026-03-14 in UTC", ts.Format(time.RFC3339))
	}
}
