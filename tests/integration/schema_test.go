//go:build integration

package integration

import (
	"context"
	"regexp"
	"testing"
)

// TestChannelNeutralSchema checks that the migrated platform store has no
// channel-specific tables, columns or functions, and no conversation layer.
func TestChannelNeutralSchema(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	banned := regexp.MustCompile(`(?i)whatsapp|waba|webhook_verify|phone|business_account|access_token|conversation|delivery_claim|channel_secret`)

	rows, err := e.db.Query(ctx, `
		SELECT table_name || '.' || column_name FROM information_schema.columns WHERE table_schema = 'public'
		UNION ALL SELECT table_name FROM information_schema.tables WHERE table_schema = 'public'
		UNION ALL SELECT routine_name FROM information_schema.routines WHERE routine_schema = 'public'
		UNION ALL SELECT indexname FROM pg_indexes WHERE schemaname = 'public'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		n++
		if banned.MatchString(name) {
			t.Errorf("channel-specific schema object: %s", name)
		}
	}
	if n == 0 {
		t.Fatal("no schema objects read")
	}
}
