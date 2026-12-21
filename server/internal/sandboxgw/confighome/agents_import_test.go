package confighome

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFixture(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readOptional(t *testing.T, path string) (string, bool) {
	t.Helper()
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "", false
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(b), true
}

func TestMemoryFileImportsAgentsMD(t *testing.T) {
	cases := []struct {
		name       string
		base, work map[string]string
		memory     string
		want       string
		wantFile   bool
	}{
		{name: "agent instructions", work: map[string]string{"AGENTS.md": "# Role\n"}, memory: "CLAUDE.md", want: "@AGENTS.md\n", wantFile: true},
		{name: "shared instructions", base: map[string]string{"AGENTS.md": "# Team\n"}, memory: "CODEBUDDY.md", want: "@AGENTS.md\n", wantFile: true},
		{name: "agent memory file keeps content", work: map[string]string{"AGENTS.md": "# Role\n", "CLAUDE.md": "Own notes.\r\n\r\n"}, memory: "CLAUDE.md", want: "Own notes.\n\n@AGENTS.md\n", wantFile: true},
		{name: "existing import", work: map[string]string{"AGENTS.md": "# Role\n", "CLAUDE.md": "Own notes.\n  @AGENTS.md  \nMore.\n"}, memory: "CLAUDE.md", want: "Own notes.\n  @AGENTS.md  \nMore.\n", wantFile: true},
		{
			name: "multiline inline example only", memory: "CLAUDE.md", wantFile: true,
			work: map[string]string{"AGENTS.md": "# Role\n", "CLAUDE.md": "Example:\n`\n@AGENTS.md\n`\n"},
			want: "Example:\n`\n@AGENTS.md\n`\n\n@AGENTS.md\n",
		},
		{
			name: "multiline inline example and live import in same paragraph", memory: "CODEBUDDY.md", wantFile: true,
			work: map[string]string{"AGENTS.md": "# Role\n", "CODEBUDDY.md": "Example:\n``\n@AGENTS.md\n``\n@AGENTS.md\n"},
			want: "Example:\n``\n@AGENTS.md\n``\n@AGENTS.md\n",
		},
		{
			name: "inline sibling is not a standalone line", memory: "CLAUDE.md", wantFile: true,
			work: map[string]string{"AGENTS.md": "# Role\n", "CLAUDE.md": "`Example:` @AGENTS.md\n"},
			want: "`Example:` @AGENTS.md\n\n@AGENTS.md\n",
		},
		{
			name: "fenced example only", memory: "CLAUDE.md", wantFile: true,
			work: map[string]string{"AGENTS.md": "# Role\n", "CLAUDE.md": "Example:\n```md\n@AGENTS.md\n```\n"},
			want: "Example:\n```md\n@AGENTS.md\n```\n\n@AGENTS.md\n",
		},
		{
			name: "fenced example and live import", memory: "CODEBUDDY.md", wantFile: true,
			work: map[string]string{"AGENTS.md": "# Role\n", "CODEBUDDY.md": "~~~md\r\n@AGENTS.md\r\n~~~\r\n@AGENTS.md\r\n"},
			want: "~~~md\r\n@AGENTS.md\r\n~~~\r\n@AGENTS.md\r\n",
		},
		{
			name: "long tilde fence and shorter inner fence", memory: "CODEBUDDY.md", wantFile: true,
			work: map[string]string{"AGENTS.md": "# Role\n", "CODEBUDDY.md": "~~~~\n~~~\n@AGENTS.md\n~~~~\n"},
			want: "~~~~\n~~~\n@AGENTS.md\n~~~~\n\n@AGENTS.md\n",
		},
		{
			name: "unterminated fence", memory: "CLAUDE.md", wantFile: true,
			work: map[string]string{"AGENTS.md": "# Role\n", "CLAUDE.md": "Example:\n```md\n@AGENTS.md\n"},
			want: "@AGENTS.md\n\nExample:\n```md\n@AGENTS.md\n",
		},
		{name: "no instructions", work: map[string]string{"rules/a.md": "rule"}, memory: "CLAUDE.md"},
		{name: "no instructions keeps memory file", work: map[string]string{"CODEBUDDY.md": "Own notes.\n"}, memory: "CODEBUDDY.md", want: "Own notes.\n", wantFile: true},
		{name: "other tools", work: map[string]string{"AGENTS.md": "# Role\n"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base, work := t.TempDir(), t.TempDir()
			for name, body := range tc.base {
				writeFixture(t, base, name, body)
			}
			for name, body := range tc.work {
				writeFixture(t, work, name, body)
			}
			home, err := Build("", ConfigHomeSpec{BaseWorkDirSrc: base, WorkDirSrc: work, MemoryFile: tc.memory})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(home) })
			if tc.memory != "" {
				got, ok := readOptional(t, filepath.Join(home, tc.memory))
				if ok != tc.wantFile || got != tc.want {
					t.Fatalf("%s = %q (exists %v), want %q (exists %v)", tc.memory, got, ok, tc.want, tc.wantFile)
				}
			}
			assertNoOtherMemoryFile(t, home, tc.memory, tc.work)
			if agents, ok := readOptional(t, filepath.Join(home, "AGENTS.md")); ok && agents != tc.work["AGENTS.md"]+tc.base["AGENTS.md"] {
				t.Fatalf("AGENTS.md changed: %q", agents)
			}
		})
	}
}

// assertNoOtherMemoryFile fails when a memory file the spec did not name
// appears without the Agent having authored it.
func assertNoOtherMemoryFile(t *testing.T, home, memory string, authored map[string]string) {
	t.Helper()
	for _, name := range []string{"CLAUDE.md", "CODEBUDDY.md"} {
		if _, own := authored[name]; name == memory || own {
			continue
		}
		if got, ok := readOptional(t, filepath.Join(home, name)); ok {
			t.Fatalf("%s written for memory file %q: %q", name, memory, got)
		}
	}
}

func TestMemoryFileRejectsPaths(t *testing.T) {
	work := t.TempDir()
	writeFixture(t, work, "AGENTS.md", "# Role\n")
	for _, name := range []string{"../CLAUDE.md", "nested/CLAUDE.md", "AGENTS.md", AgentsImportState} {
		if home, err := Build("", ConfigHomeSpec{WorkDirSrc: work, MemoryFile: name}); err == nil {
			_ = os.RemoveAll(home)
			t.Fatalf("memory file %q accepted", name)
		}
	}
}

func TestWorkspaceCannotSupplyImportState(t *testing.T) {
	base, work := t.TempDir(), t.TempDir()
	writeFixture(t, base, AgentsImportState, "shared marker")
	writeFixture(t, work, filepath.Join(AgentsImportState, "claim"), "agent marker")
	home, err := Build("", ConfigHomeSpec{BaseWorkDirSrc: base, WorkDirSrc: work, MemoryFile: "CLAUDE.md"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	if _, err := os.Stat(filepath.Join(home, AgentsImportState)); !os.IsNotExist(err) {
		t.Fatalf("workspace supplied the import marker: %v", err)
	}
}
