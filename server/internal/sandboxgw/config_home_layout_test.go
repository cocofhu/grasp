package sandboxgw

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
)

// Pin the exact files and bytes supplied to Agents during the gateway move.
func TestConfigHomeLayoutContract(t *testing.T) {
	base, overlay := t.TempDir(), t.TempDir()
	for _, input := range []struct{ dir, name, body string }{
		{base, "AGENTS.md", "Workspace instructions.\n"},
		{base, "rules/custom.md", "Workspace rule.\n"},
		{overlay, "rules/custom.md", "Agent rule.\n"},
		{overlay, "settings.json", `{"route":{"user":"kept"}}`},
	} {
		name := filepath.Join(input.dir, input.name)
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
	for _, example := range []struct {
		name   string
		locale lang.Tag
		omit   bool
		digest string
	}{
		{name: "default", digest: "809f69ea8d56f5688786cce1caa25e0de7a498fd92ee7f57416080de8a0b20de"},
		{name: "english-clarify", locale: lang.EN, omit: true, digest: "f118f5d230cf47290ce32a49fb769af4c8d9f7de9080f32ace5f96154454f2bf"},
	} {
		t.Run(example.name, func(t *testing.T) {
			home, err := BuildConfigHome(ConfigHomeSpec{
				BaseWorkDirSrc: base, WorkDirSrc: overlay,
				Language: example.locale, IncludeGraspTool: true, OmitOutcomeRule: example.omit,
				EmbeddedSkills: []string{"skills/git", "skills/live-variants"},
				MCP: []MCPServerSpec{
					{Name: "remote", URL: "https://example.test/mcp", Headers: map[string]string{"X-Fixture": "route"}},
					{Name: "local", Command: "fixture-mcp", Args: []string{"--stdio"}, Env: map[string]string{"FIXTURE_MODE": "test"}},
				},
				OpenCode: true, Codex: true, DeepSeekHarness: true,
				Settings: map[string]any{"route": map[string]any{"platform": true, "user": "replace"}},
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(home) })
			if filepath.Dir(home) != HomeBaseDir || !strings.HasPrefix(filepath.Base(home), "grasp-acp-") {
				t.Fatalf("config home outside the configured location: %s", home)
			}
			assertConfigHomeManifest(t, home, example.digest)
		})
	}
}

func assertConfigHomeManifest(t *testing.T, home, wantDigest string) {
	t.Helper()
	const expectedFiles = 22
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
