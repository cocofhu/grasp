package sandboxgw

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/sandboxgw/confighome"
)

func localConfigSeeder(t *testing.T) func(string, string) {
	t.Helper()
	// Execute the actual seed commands against a temporary root without
	// exposing a command runner on a listening socket.
	restore := SetExecHook(func(ctx context.Context, _ string, _ int, command string, input io.Reader) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "sh", "-c", command)
		cmd.Stdin = input
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("seed command %s: %v: %s", command, err, out)
		}
		return out, err
	})
	t.Cleanup(restore)
	m := &Manager{installHelpers: true}
	sb := &Sandbox{ID: "agents-import", mgr: m}
	return func(home, dst string) {
		m.EnsureConfigHome(t.Context(), sb, home, dst)
	}
}

func TestReconnectPreservesLocalMemory(t *testing.T) {
	seed := localConfigSeeder(t)
	for _, memory := range []string{"CLAUDE.md", "CODEBUDDY.md"} {
		for _, tc := range []struct {
			name, local, want, withdrawn string
			injected                     bool
		}{
			{name: "edited after injection", injected: true, local: "@AGENTS.md\nLocal note.\n", want: "@AGENTS.md\nLocal note.\n", withdrawn: "@AGENTS.md\nLocal note.\n"},
			{name: "import removed locally", injected: true, local: "My notes.\n", want: "My notes.\n\n@AGENTS.md\n", withdrawn: "My notes.\n"},
			{name: "existing unmanaged notes", local: "Old notes.\r\n\r\n", want: "Old notes.\n\n@AGENTS.md\n", withdrawn: "Old notes.\r\n\r\n"},
			{name: "unmanaged import only", local: "@AGENTS.md\n", want: "@AGENTS.md\n", withdrawn: "@AGENTS.md\n"},
			{name: "local code span", local: "Example:\n`\n@AGENTS.md\n`\n", want: "Example:\n`\n@AGENTS.md\n`\n\n@AGENTS.md\n", withdrawn: "Example:\n`\n@AGENTS.md\n`\n"},
			{name: "unclosed local fence", local: "~~~\n", want: "@AGENTS.md\n\n~~~\n", withdrawn: "~~~\n"},
			{name: "empty target directory", want: "@AGENTS.md\n"},
		} {
			t.Run(memory+"/"+tc.name, func(t *testing.T) {
				src, dst := t.TempDir(), t.TempDir()
				writeImportFixture(t, src, "AGENTS.md", "Role.\n")
				home := buildImportFixture(t, src, memory)
				if tc.injected {
					injectImportFixture(t, home, dst)
				}
				if tc.local != "" {
					writeImportFixture(t, dst, memory, tc.local)
				}
				for range 2 {
					seed(home, dst)
					assertSeededFile(t, dst, memory, tc.want)
					assertSeededFile(t, dst, "AGENTS.md", "Role.\n")
				}
				assertSeededFile(t, home, memory, "@AGENTS.md\n")
				if err := os.Remove(filepath.Join(src, "AGENTS.md")); err != nil {
					t.Fatal(err)
				}
				seed(buildImportFixture(t, src, memory), dst)
				assertSeededFile(t, dst, memory, tc.withdrawn)
				assertSeededFile(t, dst, "AGENTS.md", "")
			})
		}
	}
}

func TestReconnectDeploysAgentAuthoredMemory(t *testing.T) {
	seed := localConfigSeeder(t)
	for _, text := range []string{"Source notes.\n", "@AGENTS.md\n", ""} {
		src, dst := t.TempDir(), t.TempDir()
		writeImportFixture(t, src, "AGENTS.md", "Role.\n")
		writeImportFixture(t, src, "CLAUDE.md", text)
		writeImportFixture(t, dst, "CLAUDE.md", "Old deployment.\n")
		home := buildImportFixture(t, src, "CLAUDE.md")
		seed(home, dst)
		want, err := os.ReadFile(filepath.Join(home, "CLAUDE.md"))
		if err != nil {
			t.Fatal(err)
		}
		assertSeededFile(t, dst, "CLAUDE.md", string(want))
	}
}

func TestReconnectSkipsLocalMemorySymlink(t *testing.T) {
	seed := localConfigSeeder(t)
	src, dst, other := t.TempDir(), t.TempDir(), t.TempDir()
	writeImportFixture(t, src, "AGENTS.md", "Role.\n")
	writeImportFixture(t, other, "notes", "Private notes.\n")
	link := filepath.Join(dst, "CODEBUDDY.md")
	target := filepath.Join(other, "notes")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	seed(buildImportFixture(t, src, "CODEBUDDY.md"), dst)
	if got, err := os.Readlink(link); err != nil || got != target {
		t.Fatalf("memory link = %q, %v", got, err)
	}
	assertSeededFile(t, other, "notes", "Private notes.\n")
	assertSeededFile(t, dst, "AGENTS.md", "Role.\n")
}

func TestImportSkipsEditsSinceProbe(t *testing.T) {
	dst := t.TempDir()
	cmd, err := syncImportCmd(t.TempDir(), dst, "CLAUDE.md", "digest", []byte("Old text.\n"))
	if err != nil || cmd == nil {
		t.Fatalf("expected merge command, got %v, %v", cmd, err)
	}
	writeImportFixture(t, dst, "CLAUDE.md", "New text.\n")
	merge := exec.CommandContext(t.Context(), "sh", "-c", cmd.String())
	merge.Stdin = bytes.NewBufferString(syncAgentsImport)
	if out, err := merge.CombinedOutput(); err != nil {
		t.Fatalf("merge: %v: %s", err, out)
	}
	assertSeededFile(t, dst, "CLAUDE.md", "New text.\n")
}

// Exercise both the initial inject archive and the SSH overlay on the same
// directory. Comparing two fresh config homes cannot catch stale files.
func TestReconnectWithdrawsAgentsImport(t *testing.T) {
	seed := localConfigSeeder(t)
	for _, tc := range []importCase{
		{name: "generated Claude file", memory: "CLAUDE.md"},
		{name: "generated CodeBuddy file", memory: "CODEBUDDY.md"},
		{name: "authored notes", memory: "CLAUDE.md", original: "Notes.\n", want: "Notes.\n"},
		{name: "authored import", memory: "CODEBUDDY.md", original: "@AGENTS.md\n", removeSourceMemory: true, want: "@AGENTS.md\n"},
		{name: "both sources removed", memory: "CLAUDE.md", original: "Own notes.\r\n\r\n", removeSourceMemory: true, want: "Own notes.\r\n\r\n"},
		{name: "unterminated example", memory: "CODEBUDDY.md", original: "~~~\n@AGENTS.md\n", removeSourceMemory: true, want: "~~~\n@AGENTS.md\n"},
		{name: "edited memory", memory: "CLAUDE.md", edited: "Local edits.\n@AGENTS.md\n", want: "Local edits.\n@AGENTS.md\n"},
		{name: "edited role", memory: "CODEBUDDY.md", localRole: "User edits.\n"},
		{name: "new authored import", memory: "CLAUDE.md", replacement: "@AGENTS.md\n", want: "@AGENTS.md\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.checkReconnect(t, seed)
		})
	}
}

type importCase struct {
	name, memory, original, edited, replacement, want string
	localRole                                         string
	removeSourceMemory                                bool
}

func injectImportFixture(t *testing.T, home, dst string) {
	t.Helper()
	bundle, err := PackConfigHomeTarGz(home)
	if err != nil {
		t.Fatal(err)
	}
	untar := exec.CommandContext(t.Context(), "tar", "-C", dst, "-xzf", "-")
	untar.Stdin = bytes.NewReader(bundle)
	if err := untar.Run(); err != nil {
		t.Fatal(err)
	}
}

func (tc importCase) checkReconnect(t *testing.T, seed func(string, string)) {
	t.Helper()
	src, dst := t.TempDir(), t.TempDir()
	writeImportFixture(t, src, "AGENTS.md", "Former role.\n")
	if tc.original != "" {
		writeImportFixture(t, src, tc.memory, tc.original)
	}
	injectImportFixture(t, buildImportFixture(t, src, tc.memory), dst)
	body, err := os.ReadFile(filepath.Join(dst, tc.memory))
	if err != nil || !bytes.Contains(body, []byte("@AGENTS.md")) {
		t.Fatalf("initial memory = %q, %v", body, err)
	}
	if tc.edited != "" {
		writeImportFixture(t, dst, tc.memory, tc.edited)
	}
	if tc.localRole != "" {
		writeImportFixture(t, dst, "AGENTS.md", tc.localRole)
	}
	if err := os.Remove(filepath.Join(src, "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	if tc.removeSourceMemory {
		if err := os.Remove(filepath.Join(src, tc.memory)); err != nil {
			t.Fatal(err)
		}
	}
	if tc.replacement != "" {
		writeImportFixture(t, src, tc.memory, tc.replacement)
	}
	home := buildImportFixture(t, src, tc.memory)
	for range 2 {
		seed(home, dst)
		assertSeededFile(t, dst, "AGENTS.md", tc.localRole)
		assertSeededFile(t, dst, tc.memory, tc.want)
		assertSeededFile(t, dst, confighome.AgentsImportState, "")
	}
}

func writeImportFixture(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func buildImportFixture(t *testing.T, src, memory string) string {
	t.Helper()
	home, err := BuildConfigHome(ConfigHomeSpec{WorkDirSrc: src, MemoryFile: memory})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	return home
}

func assertSeededFile(t *testing.T, dir, name, want string) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(dir, name))
	if want == "" {
		if !os.IsNotExist(err) {
			t.Fatalf("expected %s to be absent, got %q, %v", name, got, err)
		}
	} else if err != nil || string(got) != want {
		t.Fatalf("%s after reconnect = %q, %v; want %q", name, got, err, want)
	}
}
