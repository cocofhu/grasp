package sandboxops

import (
	"bytes"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/runtime"
)

func TestBindDesktopChat(t *testing.T) {
	specs := []gateway.MCPServerSpec{
		{Name: "desktop", Command: grants.GraspDesktopBin, Args: []string{"mcp"}, Env: map[string]string{"CUSTOM": "test"}},
		{Name: "chrome-devtools", Command: "chrome-devtools-mcp"},
		{Name: "custom", Command: "another"},
	}
	first := bindDesktopChat(specs, "one")
	second := bindDesktopChat(specs, "two")
	reconnected := bindDesktopChat(specs, "one")
	const env = "GRASP_DESKTOP_CHAT"
	key := first[0].Env[env]
	if len(key) != 64 || first[1].Env[env] != key || second[0].Env[env] == key || reconnected[1].Env[env] != key {
		t.Fatal("the desktop and browser must share exactly one chat's coordination key")
	}
	if first[0].Env["CUSTOM"] != "test" || first[2].Env[env] != "" || specs[0].Env[env] != "" || specs[1].Command != "chrome-devtools-mcp" {
		t.Fatal("binding altered unrelated configuration")
	}
	if bytes.Count(runtime.MCPServersJSON(first), []byte(key)) != 2 {
		t.Fatal("missing chat identity in ACP stdio launch")
	}
}
