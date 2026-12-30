package confighome

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
)

func TestSessionGrantReplacesProfileTransportsAndClearsRevokedTools(t *testing.T) {
	source := t.TempDir()
	files := map[string]string{
		"mcp.json":      `{"mcpServers":{"grasp-tool":{"url":"http://stale"},"custom":{"command":"test"}}}`,
		"opencode.json": `{"mcp":{"grasp-tool":{"type":"remote","url":"http://stale"},"custom":{"type":"local","command":["test"]}}}`,
		"config.toml":   "[mcp_servers.grasp-tool]\nurl='http://stale'\n[mcp_servers.custom]\ncommand='test'\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(source, name), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, grant := range []bool{false, true} {
		spec := ConfigHomeSpec{WorkDirSrc: source, Backends: []clicatalog.Backend{clicatalog.BackendCodex, clicatalog.BackendOpenCode}}
		if grant {
			spec.MCP = []MCPServerSpec{{Name: grants.GraspToolMCP, URL: "http://host/mcp/sessions/one", Headers: map[string]string{"Authorization": "Bearer current"}}}
		}
		dir, err := Build(t.TempDir(), spec)
		if err != nil {
			t.Fatal(err)
		}
		for name := range files {
			filename := filepath.Join(dir, name)
			body, err := os.ReadFile(filename)
			if err != nil {
				t.Fatal(err)
			}
			text := string(body)
			if strings.Contains(text, "stale") || !strings.Contains(text, "custom") || strings.Contains(text, "grasp-tool") != grant || strings.Contains(text, "Bearer current") != grant {
				t.Fatalf("grant=%v, %s contains stale or missing server", grant, name)
			}
			if info, err := os.Stat(filename); err != nil || info.Mode().Perm() != 0600 {
				t.Fatalf("unprotected %s", name)
			}
		}
	}
}
