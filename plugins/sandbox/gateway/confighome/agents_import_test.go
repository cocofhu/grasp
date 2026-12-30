package confighome

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
)

func TestImportAgentInstructions(t *testing.T) {
	work := t.TempDir()
	write := func(dir, name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(dir, name, want string) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, name))
		if want == "" && os.IsNotExist(err) {
			return
		}
		if err != nil || string(data) != want {
			t.Fatalf("%s = %q, %v, want %q", name, data, err, want)
		}
	}
	write(work, "AGENTS.md", "# Role")
	write(work, "CLAUDE.md", "Custom notes\r\n")
	for _, backend := range clicatalog.Backends() {
		t.Run(string(backend), func(t *testing.T) {
			spec := ConfigHomeSpec{WorkDirSrc: work, Backends: []clicatalog.Backend{backend}}
			home, err := Build(t.TempDir(), spec)
			if err != nil {
				t.Fatal(err)
			}
			claude, buddy := "Custom notes\r\n", ""
			switch backend {
			case clicatalog.BackendClaudeCode:
				claude += "\r\n@AGENTS.md\r\n"
			case clicatalog.BackendCodeBuddy:
				buddy = "@AGENTS.md\n"
			}
			check(home, "CLAUDE.md", claude)
			check(home, "CODEBUDDY.md", buddy)
			check(work, "CLAUDE.md", "Custom notes\r\n")
			check(work, "CODEBUDDY.md", "")
		})
	}
	if err := os.Remove(filepath.Join(work, "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	spec := ConfigHomeSpec{WorkDirSrc: work, Backends: []clicatalog.Backend{clicatalog.BackendClaudeCode, clicatalog.BackendCodeBuddy}}
	home, err := Build(t.TempDir(), spec)
	if err != nil {
		t.Fatal(err)
	}
	check(home, "CLAUDE.md", "Custom notes\r\n")
	check(home, "CODEBUDDY.md", "")
	write(work, "AGENTS.md", "# New role")
	home, err = Build(t.TempDir(), spec)
	if err != nil {
		t.Fatal(err)
	}
	check(home, "AGENTS.md", "# New role")
	check(home, "CODEBUDDY.md", "@AGENTS.md\n")
}

func TestImportAgentsMarkdown(t *testing.T) {
	const directive = "@AGENTS.md\n"
	for _, tc := range []struct{ name, before, after string }{
		{"empty", "", directive},
		{"bare", "Notes", "Notes\n\n" + directive},
		{"standalone", "Notes\n  @AGENTS.md  \nMore", "Notes\n  @AGENTS.md  \nMore"},
		{"relative", "@./AGENTS.md\r\n", "@./AGENTS.md\r\n"},
		{"example", "`Example:` @AGENTS.md", "`Example:` @AGENTS.md\n\n" + directive},
		{"code", "`\n@AGENTS.md\n`", "`\n@AGENTS.md\n`\n\n" + directive},
		{"code and active", "`\n@AGENTS.md\n`\n@AGENTS.md", "`\n@AGENTS.md\n`\n@AGENTS.md"},
		{"fenced", "~~~md\n@AGENTS.md\n~~~", "~~~md\n@AGENTS.md\n~~~\n\n" + directive},
		{"open fence", "```md\n@AGENTS.md\n", directive + "\n```md\n@AGENTS.md\n"},
		{"indented", "    @AGENTS.md\n", "    @AGENTS.md\n\n" + directive},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := configHome{dir: t.TempDir()}
			memory := filepath.Join(h.dir, "CLAUDE.md")
			if err := os.WriteFile(filepath.Join(h.dir, "AGENTS.md"), []byte("Role"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(memory, []byte(tc.before), 0600); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := importAgents("CLAUDE.md")(h); err != nil {
					t.Fatal(err)
				}
				if b, err := os.ReadFile(memory); err != nil || string(b) != tc.after {
					t.Fatalf("got %q %v, want %q", b, err, tc.after)
				}
			}
		})
	}
}

func TestImportFailureDiscardsStagedHome(t *testing.T) {
	work, output := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "AGENTS.md"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(work, "CODEBUDDY.md"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(output, ConfigHomeSpec{WorkDirSrc: work, Backends: []clicatalog.Backend{clicatalog.BackendCodeBuddy}}); err == nil {
		t.Fatal("invalid memory file accepted")
	}
	if entries, err := os.ReadDir(output); err != nil || len(entries) != 0 {
		t.Fatal("partial config home persisted", entries, err)
	}
}
