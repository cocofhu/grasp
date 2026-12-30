package confighome

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
)

func TestAgentInstructionsAcrossBackends(t *testing.T) {
	agent := t.TempDir()
	const instructions = "# Role\r\n\r\nReview changes.\r\n"
	write := func(rel, body string) {
		t.Helper()
		path := filepath.Join(agent, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("rules/base.md", "---\nalwaysApply: true\n---\nold instructions")
	write("AGENTS.md", instructions)
	write("rules/grasp-tool.md", "retired")
	write("rules/nested/legacy.mdc", "---\nbroken: [\n---\nlegacy")
	write("rules/default.rules", "native command policy")
	write("skills/review/rules/tips.md", "skill-local file")
	write("skills/review/scripts/check.sh", "echo review")
	for _, backend := range clicatalog.Backends() {
		t.Run(string(backend), func(t *testing.T) {
			home, err := Build(t.TempDir(), ConfigHomeSpec{WorkDirSrc: agent, Backends: []clicatalog.Backend{backend}})
			if err != nil {
				t.Fatal(err)
			}
			for name, expected := range map[string]string{
				"AGENTS.md":                      instructions,
				"rules/base.md":                  "---\nalwaysApply: true\n---\nold instructions",
				"rules/grasp-tool.md":            "retired",
				"rules/nested/legacy.mdc":        "---\nbroken: [\n---\nlegacy",
				"rules/default.rules":            "native command policy",
				"skills/review/rules/tips.md":    "skill-local file",
				"skills/review/scripts/check.sh": "echo review",
			} {
				if got, err := os.ReadFile(filepath.Join(home, name)); err != nil || string(got) != expected {
					t.Errorf("%s changed: %q %v", name, got, err)
				}
			}
		})
	}
	if got, err := os.ReadFile(filepath.Join(agent, "rules/grasp-tool.md")); err != nil || string(got) != "retired" {
		t.Fatal("source changed", err)
	}
}

func TestResolvedAgentFiles(t *testing.T) {
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "AGENTS.md"), []byte("stale"), 0600); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"AGENTS.md":                    "chosen instructions",
		"skills/commit/SKILL.md":       "# Commit",
		"skills/commit/scripts/run.sh": "#!/bin/sh\n",
		"rules/guide.md":               "custom bytes\r\n",
	}
	settingsPrepared := false
	home, err := Build(t.TempDir(), ConfigHomeSpec{
		Files: files, WorkDirSrc: src,
		PrepareSettings: func(dir string) (map[string]any, error) {
			settingsPrepared = true
			for path, want := range files {
				if got, err := os.ReadFile(filepath.Join(dir, path)); err != nil || string(got) != want {
					t.Errorf("staged %s = %q, %v", path, got, err)
				}
			}
			return nil, nil
		},
	})
	if err != nil || !settingsPrepared {
		t.Fatalf("build = %q, %v, prepared = %t", home, err, settingsPrepared)
	}
	for _, path := range []string{"../skip", "/outside", "skills/../skip", ""} {
		base := t.TempDir()
		if _, err := Build(base, ConfigHomeSpec{Files: map[string]string{path: "invalid"}}); err == nil {
			t.Fatalf("accepted invalid path %q", path)
		}
		if entries, err := os.ReadDir(base); err != nil || len(entries) != 0 {
			t.Fatalf("partial files %v, %v", entries, err)
		}
	}
}
