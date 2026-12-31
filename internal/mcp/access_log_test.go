package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/no-emr/platform/internal/access"
)

// TestEveryReadToolIsLogged fails when a tool that reads a record does not go
// through an access decision that writes the access log
func TestEveryReadToolIsLogged(t *testing.T) {
	ctx := context.Background()
	authz := &fakeAuthz{}
	server := NewServer(newTools(t, graphFacts()).WithWriter(&fakeWriter{}), FixedSession("t1", []string{"read", "write"}), authz, "test")
	sT, cT := mcp.NewInMemoryTransports()
	if _, err := server.Connect(ctx, sT, nil); err != nil {
		t.Fatal(err)
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "0"}, nil).Connect(ctx, cT, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	list, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	reads := 0
	for _, tool := range list.Tools {
		_, onRecord := tool.InputSchema.(map[string]any)["properties"].(map[string]any)["patient_id"]
		if tool.Name == "list_tags" {
			if onRecord {
				t.Error("list_tags names a record; it must then be authorized")
			}
			continue
		}
		if !onRecord {
			t.Errorf("%s does not name a record", tool.Name)
			continue
		}
		authz.calls, authz.acts = nil, nil
		if _, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool.Name, Arguments: requiredArgs(tool)}); err != nil {
			t.Fatal(err)
		}
		if len(authz.acts) != 1 || authz.calls[0].Resource != "mcp:"+tool.Name || authz.calls[0].PatientID != "p1" {
			t.Errorf("%s: authorizations %+v", tool.Name, authz.calls)
			continue
		}
		if tool.Annotations != nil && tool.Annotations.ReadOnlyHint {
			reads++
			if !access.Logged(authz.acts[0]) {
				t.Errorf("%s reads the record but its action %q is not logged", tool.Name, authz.acts[0])
			}
		} else if access.Logged(authz.acts[0]) {
			t.Errorf("%s writes but was authorized as a read", tool.Name)
		}
	}
	if reads != 4 {
		t.Errorf("read tools checked = %d", reads)
	}

	// Without an authorizer every record tool is refused
	closed := NewServer(newTools(t, graphFacts()), FixedSession("t1", []string{"read"}), nil, "test")
	sT2, cT2 := mcp.NewInMemoryTransports()
	if _, err := closed.Connect(ctx, sT2, nil); err != nil {
		t.Fatal(err)
	}
	s2, _ := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "0"}, nil).Connect(ctx, cT2, nil)
	defer s2.Close()
	res, _ := s2.CallTool(ctx, &mcp.CallToolParams{Name: "get_facts", Arguments: map[string]any{"patient_id": "p1"}})
	if !res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, CodeForbidden) {
		t.Errorf("no authorizer = %+v", res)
	}
}

// requiredArgs fills a tool's required arguments with placeholder values of the right type
func requiredArgs(tool *mcp.Tool) map[string]any {
	schema := tool.InputSchema.(map[string]any)
	props := schema["properties"].(map[string]any)
	args := map[string]any{"patient_id": "p1"}
	required, _ := schema["required"].([]any)
	for _, r := range required {
		name := r.(string)
		if name == "patient_id" {
			continue
		}
		typ := props[name].(map[string]any)["type"]
		if types, ok := props[name].(map[string]any)["types"].([]any); ok {
			typ = types[len(types)-1]
		}
		if types, ok := typ.([]any); ok {
			typ = types[len(types)-1]
		}
		switch typ {
		case "number", "integer":
			args[name] = 0.9
		case "array":
			args[name] = []any{}
		case "object":
			args[name] = map[string]any{}
		case "boolean":
			args[name] = false
		default:
			args[name] = "x"
		}
	}
	return args
}
