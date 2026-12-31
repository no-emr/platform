package mcp

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/no-emr/platform/internal/tenant"
)

type fakeLimiter struct {
	err    error
	tenant string
}

func (f *fakeLimiter) Allow(_ context.Context, tenantID string) error {
	f.tenant = tenantID
	return f.err
}

func TestToolCallsAreRateLimited(t *testing.T) {
	ctx := context.Background()
	limiter := &fakeLimiter{}
	server := NewServer(newTools(t, &fakeFacts{}).WithLimiter(limiter), FixedSession("t1", []string{"read"}), &fakeAuthz{}, "test")
	clientT, serverT := mcp.NewInMemoryTransports()
	if _, err := server.Connect(ctx, serverT, nil); err != nil {
		t.Fatal(err)
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "1"}, nil).Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	call := func() (bool, string) {
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_tags", Arguments: map[string]any{"axis": "FACT"}})
		if err != nil {
			t.Fatal(err)
		}
		return res.IsError, res.Content[0].(*mcp.TextContent).Text
	}

	if failed, text := call(); failed || limiter.tenant != "t1" {
		t.Errorf("under the limit: %s (counted for %q)", text, limiter.tenant)
	}
	limiter.err = &tenant.LimitError{Period: "day", RetryAfter: time.Minute}
	if failed, text := call(); !failed || !strings.Contains(text, CodeRateLimited) || !strings.Contains(text, `"retry_after_seconds":60`) {
		t.Errorf("over the limit: %s", text)
	}
	limiter.err = errors.New("db down")
	if failed, text := call(); !failed || !strings.Contains(text, CodeDatabaseError) || strings.Contains(text, "db down") {
		t.Errorf("limiter failure: %s", text)
	}
}
