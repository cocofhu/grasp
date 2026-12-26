package mcptest

import (
	"encoding/json"
	"net/http"
	"testing"

	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
)

// Call goes through the installed provider and the normal scope and grant checks.
func Call(t testing.TB, host *mcp.Host, name string, call toolapi.Invocation) (string, bool) {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": name, "arguments": call.Arguments},
	})
	if err != nil {
		t.Fatal(err)
	}
	status, reply := host.ServeRPC(call.SessionID, call.Token, body)
	var response struct {
		Result struct {
			IsError bool
			Content []struct{ Text string }
		}
	}
	if err := json.Unmarshal(reply, &response); err != nil || status != http.StatusOK || len(response.Result.Content) != 1 {
		t.Fatalf("%s: HTTP %d %s (%v)", name, status, reply, err)
	}
	return response.Result.Content[0].Text, response.Result.IsError
}
