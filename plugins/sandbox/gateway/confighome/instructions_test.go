package confighome

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
)

func TestAgentInstructionsAcrossBackends(t *testing.T) {
	const instructions = "# Role\r\n\r\nReview changes.\r\n"
	files := map[string]string{
		"AGENTS.md":                      instructions,
		"rules/base.md":                  "---\nalwaysApply: true\n---\nold instructions",
		"rules/grasp-tool.md":            "retired",
		"rules/nested/legacy.mdc":        "---\nbroken: [\n---\nlegacy",
		"rules/default.rules":            "native command policy",
		"skills/review/rules/tips.md":    "skill-local file",
		"skills/review/scripts/check.sh": "echo review",
	}
	for _, backend := range clicatalog.Backends() {
		t.Run(string(backend), func(t *testing.T) {
			home, err := Build(t.TempDir(), ConfigHomeSpec{Files: files, Backends: []clicatalog.Backend{backend}})
			if err != nil {
				t.Fatal(err)
			}
			for name, expected := range files {
				if got, err := os.ReadFile(filepath.Join(home, name)); err != nil || string(got) != expected {
					t.Errorf("%s changed: %q %v", name, got, err)
				}
			}
		})
	}
	if files["rules/grasp-tool.md"] != "retired" {
		t.Fatal("source changed")
	}
}

func TestResolvedAgentFiles(t *testing.T) {
	files := map[string]string{
		"AGENTS.md":                    "chosen instructions",
		"skills/commit/SKILL.md":       "# Commit",
		"skills/commit/scripts/run.sh": "#!/bin/sh\n",
		"rules/guide.md":               "custom bytes\r\n",
	}
	settingsPrepared := false
	home, err := Build(t.TempDir(), ConfigHomeSpec{
		Files: files,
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
