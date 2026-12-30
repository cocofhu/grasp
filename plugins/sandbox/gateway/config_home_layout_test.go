package gateway

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
)

// Pin the exact files and bytes supplied to Agents during the gateway move.
func TestConfigHomeLayoutContract(t *testing.T) {
	agent := t.TempDir()
	for _, input := range []struct{ name, body string }{
		{"AGENTS.md", "Workspace instructions.\n"},
		{"skills/demo/SKILL.md", "Agent skill.\n"},
		{"settings.json", `{"route":{"user":"kept"}}`},
	} {
		name := filepath.Join(agent, input.name)
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(input.body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	oldBase := HomeBaseDir
	HomeBaseDir = filepath.Join(t.TempDir(), "work")
	t.Cleanup(func() { HomeBaseDir = oldBase })
	home, err := BuildConfigHome(ConfigHomeSpec{
		WorkDirSrc: agent,
		MCP: []MCPServerSpec{
			{Name: "remote", URL: "https://example.test/mcp", Headers: map[string]string{"X-Fixture": "route"}},
			{Name: "local", Command: "fixture-mcp", Args: []string{"--stdio"}, Env: map[string]string{"FIXTURE_MODE": "test"}},
		},
		Backends: []clicatalog.Backend{clicatalog.BackendOpenCode, clicatalog.BackendCodex, clicatalog.BackendDeepSeekHarness},
		Settings: map[string]any{"route": map[string]any{"platform": true, "user": "replace"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	if filepath.Dir(home) != HomeBaseDir || !strings.HasPrefix(filepath.Base(home), "grasp-acp-") {
		t.Fatalf("config home outside the configured location: %s", home)
	}
	assertConfigHomeManifest(t, home, "4ca8ec9a92b259c863b5b469ef86675ff4f57709df3ffeb2a239852ff45a232d")
}

func assertConfigHomeManifest(t *testing.T, home, wantDigest string) {
	t.Helper()
	const expectedFiles = 6
	hash := sha256.New()
	count := 0
	err := filepath.WalkDir(home, func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		relative, err := filepath.Rel(home, name)
		if err != nil {
			return err
		}
		body, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		count++
		_, err = fmt.Fprintf(hash, "%s %x\n", filepath.ToSlash(relative), sha256.Sum256(body))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if digest := fmt.Sprintf("%x", hash.Sum(nil)); count != expectedFiles || digest != wantDigest {
		t.Fatalf("config home manifest: %d files with digest %s", count, digest)
	}
}
