package gateway

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestNoSelectedHelpersSkipsSSH(t *testing.T) {
	creds := startSSHOutputServer(t, func(ssh.Channel, string, []byte) uint32 {
		t.Error("unexpected helper command")
		return 1
	}, func() { t.Error("unexpected SSH connection") })
	m := NewManager(nil, ManagerOptions{InstallationID: testInstallationID, SyncConfigHome: true})
	sb := &Sandbox{ID: "minimal", SSHHost: creds.host, SSHPort: creds.port, mgr: m}
	m.EnsureHelpers(t.Context(), sb)
}

func TestSeedHelpersReusesOneSSHConnection(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "usr/local/bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	var connections, commands, failures atomic.Int32
	creds := startSSHOutputServer(t, func(channel ssh.Channel, command string, input []byte) uint32 {
		commands.Add(1)
		if command != "'tar' '-C' '/' '-xf' '-'" {
			failures.Add(1)
			_, _ = fmt.Fprintf(channel.Stderr(), "unexpected command %q", command)
			return 1
		}
		cmd := exec.Command("tar", "-C", root, "-xf", "-")
		cmd.Stdin = bytes.NewReader(input)
		cmd.Stdout, cmd.Stderr = channel, channel.Stderr()
		if err := cmd.Run(); err != nil {
			failures.Add(1)
			return 1
		}
		return 0
	}, func() { connections.Add(1) })
	m := &Manager{uploadScript: "test upload", hostKeys: creds.hostKeys}
	sb := &Sandbox{ID: "seed-helpers", SSHHost: creds.host, SSHPort: creds.port, mgr: m}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	m.EnsureHelpers(ctx, sb)
	if connections.Load() != 1 || commands.Load() != 1 {
		t.Fatalf("connections=%d commands=%d; want one authenticated connection for installation", connections.Load(), commands.Load())
	}
	if failures.Load() != 0 {
		t.Fatalf("helper command failures=%d", failures.Load())
	}
	path := filepath.Join(root, artifactUploadPath)
	body, err := os.ReadFile(path)
	if err != nil || string(body) != m.uploadScript {
		t.Fatalf("installed %s differs from helper: %v", path, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o755 {
		t.Fatalf("mode %s: %v %v", path, info, err)
	}
}

func TestSeedHelpersFailureIsNonfatalAndHeals(t *testing.T) {
	gw, _ := newInlineGW(t)
	m := NewManager(gw, ManagerOptions{InstallationID: testInstallationID})
	m.SetArtifactUpload("test upload")
	calls := 0
	restore := SetExecHook(func(_ context.Context, _ string, _ int, _ string, stdin io.Reader) ([]byte, error) {
		calls++
		if stdin != nil {
			_, _ = io.Copy(io.Discard, stdin)
		}
		if calls == 1 {
			return []byte("temporary install failure"), fmt.Errorf("remote failure")
		}
		return nil, nil
	})
	defer restore()
	sb, err := m.Create(t.Context(), Spec{Name: "helper-failure", Env: map[string]string{BridgePasswordEnv: testBridgePassword}})
	if err != nil || sb == nil || calls != 1 {
		t.Fatalf("best-effort create: sb=%v err=%v calls=%d", sb, err, calls)
	}
	m.EnsureHelpers(t.Context(), sb)
	if calls != 2 {
		t.Fatalf("healing did not retry installation: calls=%d", calls)
	}
}
