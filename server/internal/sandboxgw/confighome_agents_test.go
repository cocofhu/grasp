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

// Exercise both the initial inject archive and the SSH overlay on the same
// directory. Comparing two fresh config homes cannot catch stale files.
func TestReconnectWithdrawsAgentsImport(t *testing.T) {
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
			tc.checkReconnect(t, m, sb)
		})
	}
}

type importCase struct {
	name, memory, original, edited, replacement, want string
	localRole                                         string
	removeSourceMemory                                bool
}

func (tc importCase) checkReconnect(t *testing.T, m *Manager, sb *Sandbox) {
	t.Helper()
	src, dst := t.TempDir(), t.TempDir()
	writeImportFixture(t, src, "AGENTS.md", "Former role.\n")
	if tc.original != "" {
		writeImportFixture(t, src, tc.memory, tc.original)
	}
	bundle, err := PackConfigHomeTarGz(buildImportFixture(t, src, tc.memory))
	if err != nil {
		t.Fatal(err)
	}
	untar := exec.CommandContext(t.Context(), "tar", "-C", dst, "-xzf", "-")
	untar.Stdin = bytes.NewReader(bundle)
	if err := untar.Run(); err != nil {
		t.Fatal(err)
	}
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
		m.EnsureConfigHome(t.Context(), sb, home, dst)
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
