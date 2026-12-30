package confighome

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
)

func TestFollowBrowserMCP(t *testing.T) {
	in := []MCPServerSpec{
		{Name: "chrome-devtools", Command: "chrome-devtools-mcp", Args: []string{"--browser-url=http://127.0.0.1:9222"}},
		{Name: "my-browser", Command: "/usr/local/bin/chrome-devtools-mcp"},
		{Name: "chrome-devtools", Command: "npx", Args: []string{"chrome-devtools-mcp@latest"}},
		{Name: "chrome-devtools", URL: "http://host/mcp"},
		{Name: "desktop", Command: grants.GraspDesktopBin, Args: []string{"mcp"}},
	}
	orig := append([]MCPServerSpec(nil), in...)
	out := FollowBrowserMCP(in)
	if !reflect.DeepEqual(in, orig) {
		t.Fatalf("input mutated: %v", in)
	}
	wantArgs := [][]string{
		{"browser-mcp", "--", "chrome-devtools-mcp", "--browser-url=http://127.0.0.1:9222"},
		{"browser-mcp", "--", "/usr/local/bin/chrome-devtools-mcp"},
		{"browser-mcp", "--", "npx", "chrome-devtools-mcp@latest"},
	}
	for i, want := range wantArgs {
		if out[i].Command != grants.GraspDesktopBin || !reflect.DeepEqual(out[i].Args, want) || out[i].Name != in[i].Name {
			t.Fatalf("spec %d = %+v", i, out[i])
		}
	}
	if !reflect.DeepEqual(out[3:], in[3:]) {
		t.Fatalf("other servers changed: %+v", out[3:])
	}
	if again := FollowBrowserMCP(out); !reflect.DeepEqual(again, out) {
		t.Fatalf("wrapped twice: %+v", again)
	}
	if got := FollowBrowserMCP(nil); len(got) != 0 {
		t.Fatalf("nil: %v", got)
	}
}

func TestBrowserMCPLaunchRequiresRuntime(t *testing.T) {
	spec := FollowBrowserMCP([]MCPServerSpec{{Name: "chrome-devtools", Command: "chrome-devtools-mcp", Args: []string{"a b"}}})[0]
	if spec.Command != grants.GraspDesktopBin || !reflect.DeepEqual(spec.Args, []string{"browser-mcp", "--", "chrome-devtools-mcp", "a b"}) {
		t.Fatalf("invalid browser command: %+v", spec)
	}
}

func TestBuildConfigHomeWrapsBrowserMCP(t *testing.T) {
	browser := MCPServerSpec{Name: "chrome-devtools", Command: "chrome-devtools-mcp", Args: []string{"--browser-url=http://127.0.0.1:9222"}}
	dir, err := Build(t.TempDir(), ConfigHomeSpec{MCP: []MCPServerSpec{browser}, Backends: []clicatalog.Backend{clicatalog.BackendOpenCode, clicatalog.BackendCodex}})
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "mcp.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		MCPServers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	got := doc.MCPServers["chrome-devtools"]
	if got.Command != grants.GraspDesktopBin || len(got.Args) != 4 || got.Args[2] != "chrome-devtools-mcp" {
		t.Fatalf("mcp.json browser = %+v", got)
	}
	for _, name := range []string{"opencode.json", "config.toml"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "browser-mcp") {
			t.Fatalf("%s not wrapped: %s", name, b)
		}
	}
}
