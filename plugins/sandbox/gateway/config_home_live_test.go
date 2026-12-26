package gateway

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Use the isolated B5 listener configured on the test Gateway.
func TestLiveRunnerConfigHomeInject(t *testing.T) {
	gw := liveRunner(t)

	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	mcpBody := `{"mcpServers":{"grasp-tool":{"url":"http://api.example.com/mcp/sessions/live-inject-test","headers":{"Authorization":"Bearer live-tok"}}}}`
	if err := os.WriteFile(filepath.Join(home, "mcp.json"), []byte(mcpBody), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "rules", "base.md"), []byte("# live inject rule\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	name := NewContainerName()
	opts := liveOptions(t, name)
	m := NewManager(gw, opts)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()

	sb, err := m.Create(ctx, Spec{
		Name:       name,
		ConfigHome: home,
		ConfigRoot: "/root/.cursor",
		Env: map[string]string{
			"GRASP_ARTIFACT_URL":   "http://api.example.com/mcp/sessions/live-inject-test",
			"GRASP_ARTIFACT_TOKEN": "live-tok",
			"SKIP_INNER_DOCKER":    "1",
			BridgePasswordEnv:      "live-inject-pw",
		},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() {
		_ = m.DestroyByName(context.Background(), sb.ID)
	})

	lsCmd, _ := newSafeCmd("ls", "-la", "/root/.cursor", "/root/.cursor/rules")
	listing, _ := sb.creds().run(ctx, 30*time.Second, lsCmd)
	catMCP, err := newSafeCmd("cat", "--", "/root/.cursor/mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sb.creds().run(ctx, 30*time.Second, catMCP)
	if err != nil {
		t.Fatalf("read mcp.json: %v\nls:\n%s\ncat:\n%s", err, listing, raw)
	}
	if !strings.Contains(string(raw), "api.example.com/mcp/sessions/live-inject-test") {
		t.Fatalf("mcp.json missing expected URL (inject before start failed?)\nls:\n%s\nbody:\n%s", listing, raw)
	}
	catRule, err := newSafeCmd("cat", "--", "/root/.cursor/rules/base.md")
	if err != nil {
		t.Fatal(err)
	}
	rule, err := sb.creds().run(ctx, 30*time.Second, catRule)
	if err != nil || !strings.Contains(string(rule), "live inject rule") {
		t.Fatalf("rules/base.md missing: %v\n%s\nls:\n%s", err, rule, listing)
	}
	t.Logf("live inject OK id=%s ssh=%s:%d", sb.ID, sb.SSHHost, sb.SSHPort)
}
