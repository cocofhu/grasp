package sandbox

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestFollowBrowserMCP(t *testing.T) {
	in := []MCPServerSpec{
		{Name: "chrome-devtools", Command: "chrome-devtools-mcp", Args: []string{"--browser-url=http://127.0.0.1:9222"}},
		{Name: "my-browser", Command: "/usr/local/bin/chrome-devtools-mcp"},
		{Name: "chrome-devtools", Command: "npx", Args: []string{"chrome-devtools-mcp@latest"}},
		{Name: "chrome-devtools", URL: "http://host/mcp"},
		{Name: "desktop", Command: GraspDesktopBin, Args: []string{"mcp"}},
	}
	orig := append([]MCPServerSpec(nil), in...)
	out := FollowBrowserMCP(in)
	if !reflect.DeepEqual(in, orig) {
		t.Fatalf("input mutated: %v", in)
	}
	wantArgs := [][]string{
		{"-c", browserMCPLaunch, "grasp-browser-mcp", "chrome-devtools-mcp", "--browser-url=http://127.0.0.1:9222"},
		{"-c", browserMCPLaunch, "grasp-browser-mcp", "/usr/local/bin/chrome-devtools-mcp"},
		{"-c", browserMCPLaunch, "grasp-browser-mcp", "npx", "chrome-devtools-mcp@latest"},
	}
	for i, want := range wantArgs {
		if out[i].Command != "/bin/sh" || !reflect.DeepEqual(out[i].Args, want) || out[i].Name != in[i].Name {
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

// TestBrowserMCPLaunchRunsCommand runs the launch script with a stand-in MCP.
// It must reach the MCP with its arguments intact, directly when the runtime
// bundle lacks the proxy and through it (which relays stdout) otherwise.
func TestBrowserMCPLaunchRunsCommand(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "chrome-devtools-mcp")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\necho \"bare $*\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	spec := FollowBrowserMCP([]MCPServerSpec{{Name: "chrome-devtools", Command: fake, Args: []string{"--browser-url=x", "a b"}}})[0]
	out, err := exec.Command(spec.Command, spec.Args...).Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(out)); got != "bare --browser-url=x a b" {
		t.Fatalf("got %q", got)
	}
}

func TestBuildConfigHomeWrapsBrowserMCP(t *testing.T) {
	HomeBaseDir = ""
	browser := MCPServerSpec{Name: "chrome-devtools", Command: "chrome-devtools-mcp", Args: []string{"--browser-url=http://127.0.0.1:9222"}}
	dir, err := BuildConfigHome(ConfigHomeSpec{MCP: []MCPServerSpec{browser}, OpenCode: true, Codex: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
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
	if got.Command != "/bin/sh" || len(got.Args) != 5 || got.Args[3] != "chrome-devtools-mcp" {
		t.Fatalf("mcp.json browser = %+v", got)
	}
	for _, name := range []string{"opencode.json", "config.toml"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "browser-mcp --check") {
			t.Fatalf("%s not wrapped: %s", name, b)
		}
	}
}
