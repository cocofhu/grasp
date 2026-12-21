package gateway

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestWorkspaceArchiveCommands(t *testing.T) {
	var commands []string
	var restored string
	restore := SetExecHook(func(_ context.Context, _ string, _ int, command string, stdin io.Reader) ([]byte, error) {
		commands = append(commands, command)
		if stdin != nil && strings.Contains(command, "-xzf") {
			b, _ := io.ReadAll(stdin)
			restored = string(b)
		}
		if strings.Contains(command, "'bash' '-s' '--'") {
			script, err := io.ReadAll(stdin)
			if err != nil || !strings.Contains(string(script), "tar -czf") {
				t.Fatalf("archive script: %q %v", script, err)
			}
			return []byte("archive"), nil
		}
		return nil, nil
	})
	defer restore()
	sb := &Sandbox{ID: "sb", WorkspaceDir: "/root/workspace"}
	rc, err := sb.ArchiveWorkspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(data) != "archive" {
		t.Fatalf("archive: %q", data)
	}
	if err := sb.RestoreWorkspace(context.Background(), "backup", strings.NewReader("archive")); err != nil {
		t.Fatal(err)
	}
	if len(commands) != 5 || restored != "archive" {
		t.Fatalf("commands %q restored %q", commands, restored)
	}
	archive := commands[0]
	for _, want := range []string{"bash", "/root/workspace", "node_modules", ".venv"} {
		if !strings.Contains(archive, want) {
			t.Fatalf("archive command %q lacks %q", archive, want)
		}
	}
	if !strings.Contains(commands[1], "mkdir") || !strings.Contains(commands[2], "prepare") || !strings.Contains(commands[4], "publish") || !strings.Contains(commands[3], "-xzf") {
		t.Fatalf("restore commands: %q", commands[1:])
	}
}

func TestWorkspaceRestorePreservesDeletionsAndHiddenFiles(t *testing.T) {
	root := t.TempDir()
	source, target := filepath.Join(root, "source"), filepath.Join(root, "target")
	for _, dir := range []string{source, target} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(source, ".saved"), []byte("uncommitted work"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "deleted-in-snapshot"), []byte("fresh clone"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(SetExecHook(func(ctx context.Context, _ string, _ int, command string, stdin io.Reader) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "bash", "-c", command)
		cmd.Stdin = stdin
		return cmd.CombinedOutput()
	}))
	archive, err := (&Sandbox{WorkspaceDir: source}).ArchiveWorkspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(archive)
	_ = archive.Close()
	if err != nil {
		t.Fatal(err)
	}
	sb := &Sandbox{WorkspaceDir: target}
	if err := sb.RestoreWorkspace(t.Context(), "backup", bytes.NewReader(data)); err == nil {
		t.Fatal("replaced an existing workspace")
	}
	if original, err := os.ReadFile(filepath.Join(target, "deleted-in-snapshot")); err != nil || string(original) != "fresh clone" {
		t.Fatal("pre-existing data changed")
	}
	if err := os.Remove(filepath.Join(target, "deleted-in-snapshot")); err != nil {
		t.Fatal(err)
	}
	if err := sb.RestoreWorkspace(t.Context(), "backup", bytes.NewReader(data[:len(data)/2])); err == nil {
		t.Fatal("restored truncated archive")
	}
	if _, err := os.Stat(filepath.Join(target, ".saved")); !os.IsNotExist(err) {
		t.Fatal("partial restore leaked into workspace")
	}
	if err := sb.RestoreWorkspace(context.Background(), "backup", bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(target, ".saved")); err != nil || string(data) != "uncommitted work" {
		t.Fatalf("saved hidden file = %q %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(target, "deleted-in-snapshot")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("restore resurrected deleted file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(target, ".saved"), []byte("changed after restore"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := sb.RestoreWorkspace(t.Context(), "backup", bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	if after, err := os.ReadFile(filepath.Join(target, ".saved")); err != nil || string(after) != "changed after restore" {
		t.Fatal("retry overwrote post-restore work")
	}
}

func TestWorkspaceArchiveFailures(t *testing.T) {
	empty := &Sandbox{}
	if _, err := empty.ArchiveWorkspace(context.Background()); err == nil {
		t.Fatal("archived without a workspace")
	}
	if err := empty.RestoreWorkspace(context.Background(), "backup", strings.NewReader("")); err == nil {
		t.Fatal("restored without a workspace")
	}
	bad := &Sandbox{WorkspaceDir: "/root/work space"}
	if _, err := bad.ArchiveWorkspace(context.Background()); err == nil {
		t.Fatal("unsafe workspace path accepted")
	}
	if err := bad.RestoreWorkspace(context.Background(), "backup", strings.NewReader("")); err == nil {
		t.Fatal("unsafe workspace path accepted for restore")
	}

	restore := SetExecHook(func(_ context.Context, _ string, _ int, command string, _ io.Reader) ([]byte, error) {
		if strings.Contains(command, "-xzf") {
			return []byte("noise\ntar: unexpected end of file"), errors.New("exit 2")
		}
		if strings.Contains(command, "'bash' '-s' '--'") {
			return nil, errors.New("tar failed")
		}
		return nil, nil
	})
	defer restore()
	sb := &Sandbox{WorkspaceDir: "/root/workspace"}
	if _, err := sb.ArchiveWorkspace(context.Background()); err == nil {
		t.Fatal("archive error swallowed")
	}
	if err := sb.RestoreWorkspace(context.Background(), "backup", strings.NewReader("x")); err == nil || err.Error() != "restore workspace: tar: unexpected end of file" {
		t.Fatalf("restore error: %v", err)
	}
	restoreMkdir := SetExecHook(func(_ context.Context, _ string, _ int, command string, _ io.Reader) ([]byte, error) {
		if strings.Contains(command, "mkdir") {
			return nil, errors.New("read-only file system")
		}
		return nil, errors.New("plain failure")
	})
	defer restoreMkdir()
	if err := sb.RestoreWorkspace(context.Background(), "backup", strings.NewReader("x")); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Fatalf("mkdir error: %v", err)
	}
}

func TestGatewayDriverAndStop(t *testing.T) {
	var stopped string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/healthz":
			_, _ = io.WriteString(w, `{"status":"ok","driver":"e2b"}`)
		case strings.HasSuffix(r.URL.Path, "/stop"):
			stopped = r.URL.Path
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	m := NewManager(fixtureRunnerClient(srv.URL, ""), ManagerOptions{InstallationID: testInstallationID})
	if kind, err := m.RecoveryKind(context.Background(), localID("sb-1")); err != nil || kind != "snapshot" {
		t.Fatal("e2b driver not detected")
	}
	if err := m.Stop(context.Background(), localID("sb-1"), 1); err != nil || stopped != "/api/v1/sandboxes/sb-1/stop" {
		t.Fatalf("stop: %v %q", err, stopped)
	}
	if _, err := m.gw.Driver(context.Background(), qualifiedGatewayID("missing", "sb")); err == nil {
		t.Fatal("unknown gateway binding resolved")
	}
	none := &Manager{}
	if _, err := none.RecoveryKind(context.Background(), "x"); err == nil || none.Stop(context.Background(), "x", 1) == nil {
		t.Fatal("manager without gateway")
	}
	srv.Close()
	if _, err := m.RecoveryKind(context.Background(), localID("sb-1")); err == nil {
		t.Fatal("unreachable gateway reported e2b")
	}
}

func TestArchiveWorkspaceSSHRejectsPartialOutput(t *testing.T) {
	payload := bytes.Repeat([]byte{0x1f, 0x8b, 0, 0xff}, 32<<10)
	for _, tc := range []struct {
		name   string
		status uint32
	}{
		{"complete", 0}, {"interrupted", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			creds := startSSHOutputServer(t, func(ch ssh.Channel, command string, _ []byte) uint32 {
				if !strings.Contains(command, "'bash' '-s' '--'") || !strings.Contains(command, "/root/workspace") {
					t.Errorf("unexpected command %q", command)
				}
				if _, err := ch.Write(payload); err != nil {
					t.Error(err)
				}
				_, _ = io.WriteString(ch.Stderr(), "tar diagnostic")
				return tc.status
			})
			sb := &Sandbox{WorkspaceDir: "/root/workspace", SSHHost: creds.host, SSHPort: creds.port}
			rc, err := sb.ArchiveWorkspace(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			data, readErr := io.ReadAll(rc)
			if err := rc.Close(); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(data, payload) || (readErr != nil) != (tc.status != 0) {
				t.Fatalf("received %d bytes, read error %v for exit %d", len(data), readErr, tc.status)
			}
		})
	}
}

func TestWorkspaceStampMatchesArchiveSelection(t *testing.T) {
	root := t.TempDir()
	cache := filepath.Join(root, "node_modules")
	if err := os.Mkdir(cache, 0700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(SetExecHook(func(ctx context.Context, _ string, _ int, command string, in io.Reader) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "bash", "-c", command)
		cmd.Stdin = in
		return cmd.Output()
	}))
	sb := &Sandbox{WorkspaceDir: root}
	stamp := func() string {
		t.Helper()
		value, err := sb.WorkspaceStamp(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	before := stamp()
	if err := os.WriteFile(filepath.Join(cache, "index.js"), []byte("cache"), 0600); err != nil {
		t.Fatal(err)
	}
	if stamp() != before {
		t.Fatal("excluded cache invalidated the file backup")
	}
	path := filepath.Join(root, "new.txt")
	if err := os.WriteFile(path, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if stamp() == before {
		t.Fatal("missed new file")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if stamp() != before {
		t.Fatal("unstable stamp for unchanged file set")
	}
	t.Cleanup(SetExecHook(func(context.Context, string, int, string, io.Reader) ([]byte, error) { return []byte("partial"), nil }))
	if _, err := sb.WorkspaceStamp(t.Context()); err == nil {
		t.Fatal("missing stamp accepted")
	}
}

func TestRestoreWorkspaceChecksBeforePublication(t *testing.T) {
	lost := errors.New("writer changed")
	unpacked, published := false, false
	t.Cleanup(SetExecHook(func(_ context.Context, _ string, _ int, cmd string, _ io.Reader) ([]byte, error) {
		if strings.Contains(cmd, "-xzf") {
			unpacked = true
		}
		if strings.Contains(cmd, "'publish'") {
			published = true
		}
		return nil, nil
	}))
	sb := &Sandbox{ID: "guest", WorkspaceDir: "/root/workspace"}
	err := sb.RestoreWorkspaceChecked(t.Context(), "backup", strings.NewReader("archive"), func(context.Context) error {
		if unpacked {
			return lost
		}
		return nil
	})
	if !errors.Is(err, lost) || !unpacked || published {
		t.Fatalf("published after takeover: unpacked=%v published=%v err=%v", unpacked, published, err)
	}
}
