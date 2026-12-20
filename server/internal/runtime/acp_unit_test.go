package runtime

import (
	"encoding/json"
	"testing"

	"github.com/cocofhu/grasp/internal/agentcapabilities"
	"github.com/cocofhu/grasp/internal/gateway"
)

func TestSubstHelpers(t *testing.T) {
	vars := map[string]string{"A": "x", "B": "y"}
	if got := SubstVars("${A}-${B}", vars); got != "x-y" {
		t.Errorf("SubstVars = %q", got)
	}
	if got := SubstMap(map[string]string{"k": "${A}"}, vars); got["k"] != "x" {
		t.Errorf("SubstMap = %v", got)
	}
	if got := SubstSlice([]string{"${B}"}, vars); got[0] != "y" {
		t.Errorf("SubstSlice = %v", got)
	}
	if SubstMap(nil, vars) != nil || SubstSlice(nil, vars) != nil {
		t.Error("nil inputs should return nil")
	}
}

func TestMCPServersJSONWrapsBrowserMCP(t *testing.T) {
	raw := MCPServersJSON([]gateway.MCPServerSpec{{Name: "chrome-devtools", Command: "chrome-devtools-mcp", Args: []string{"--browser-url=http://127.0.0.1:9222"}}})
	var servers []struct {
		Command string   `json:"command"`
		Args    []string `json:"args"`
	}
	if err := json.Unmarshal(raw, &servers); err != nil {
		t.Fatal(err)
	}
	if len(servers) != 1 || servers[0].Command != agentcapabilities.GraspDesktopBin || len(servers[0].Args) != 4 || servers[0].Args[0] != "browser-mcp" || servers[0].Args[1] != "--" || servers[0].Args[2] != "chrome-devtools-mcp" || servers[0].Args[3] != "--browser-url=http://127.0.0.1:9222" {
		t.Fatalf("servers = %+v", servers)
	}
}
