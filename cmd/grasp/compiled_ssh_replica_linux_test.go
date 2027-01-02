package main

import (
	"crypto/rand"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/internal/databasetest/objecttest"
	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

// The parent supplies an isolated Runner root and switches both pool roles
// without replacing the guest. Only the two ends of SSH use test keys.
func TestCompiledSSHReplicaHandoff(t *testing.T) {
	plugintest.Requires(t, "ssh-gateway")
	dir := os.Getenv("TEST_SSH_RUN")
	if dir == "" || os.Getenv("TEST_POSTGRES_DSN") == "" {
		t.Skip("run test-runner-registration.sh")
	}
	cfg := compiledIntegrationConfig(t)
	prepareSSHGuest(t, dir, cfg.Sandbox.SSHKeyPath)
	url := os.Getenv("TEST_RUNNER_CONTROL")
	client, err := gateway.NewConfiguredGatewayClient(config.SandboxConfig{Pools: []config.PoolConfig{{ID: "local", ControlURL: url, APIKey: os.Getenv("TEST_POOL_KEY")}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	id := os.Getenv("TEST_GUEST_ID")
	gw := startCompiledSSHGateway(t, cfg, &sshTestGuest{client, id}, false)
	first := gw.connect(t)
	marker := rand.Text()
	checkSSHCommand(t, first, "save "+marker, "sandbox:save "+marker)
	waitSSHWorkers(t, dir, 1)

	resp, err := (&http.Client{Timeout: 15 * time.Second}).Get(url + "/handoff")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatal("handoff failed", resp.Status)
	}
	gw.assertDisconnected(t, first, "Runner handoff")
	waitSSHWorkers(t, dir, 0)

	live := gw.connect(t)
	checkSSHCommand(t, live, "read", marker)
	key, err := gateway.LoadDataPlaneKey(cfg.Sandbox.SSHKeyPath)
	if err != nil {
		t.Fatal(err)
	}
	mgr := gateway.NewManager(client, gateway.ManagerOptions{ResourceOwner: sandboxtest.ResourceOwner, SSHKey: key})
	sb, err := mgr.Attach(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	neighbor, err := sb.DialSSH(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = neighbor.Close() }()
	checkSSHCommand(t, neighbor.Client, "read", marker)
	waitSSHWorkers(t, dir, 2)
	row, err := gw.project.sandboxes.Get(gw.sandboxID)
	if err != nil || len(row.WorkspaceLeases.External) != 1 {
		t.Fatal("missing shared lease", err)
	}
	if err := gw.core.Identity.Service.SSHKeys.Delete(t.Context(), "alice", gw.keyID); err != nil {
		t.Fatal(err)
	}
	gw.assertDisconnected(t, live, "key revocation")
	gw.assertDenied(t, "revoked key reconnected after handoff")
	waitSSHWorkers(t, dir, 1)
	checkSSHCommand(t, neighbor.Client, "read", marker)
	_ = neighbor.Close()
	waitSSHWorkers(t, dir, 0)
	t.Log("same workspace after handoff, revoked stream and lease released, adjacent SSH stream survived")
}

func checkSSHCommand(t *testing.T, cli *ssh.Client, command, want string) {
	t.Helper()
	sess, err := cli.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	if out, err := sess.Output(command); err != nil || string(out) != want {
		t.Fatalf("workspace reply %q, %v", out, err)
	}
}

func waitSSHWorkers(t *testing.T, dir string, want int) {
	t.Helper()
	sandboxtest.WaitFor(t, "active SSH workers", func() bool {
		files, err := filepath.Glob(filepath.Join(dir, "active-*"))
		if err != nil {
			t.Fatal(err)
		}
		// The daemon can kill the inetd child on link loss. Count live
		// processes even when the child had no chance to clean up.
		active := 0
		for _, file := range files {
			pid := strings.TrimPrefix(filepath.Base(file), "active-")
			if _, err := os.Stat("/proc/" + pid); err == nil {
				active++
			} else if !os.IsNotExist(err) {
				t.Fatal(err)
			}
		}
		return active == want
	})
}

func prepareSSHGuest(t *testing.T, dir, path string) {
	t.Helper()
	key, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.ParsePrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	host, err := os.ReadFile(objecttest.SSHKey(t))
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"host": host, "authorized": signer.PublicKey().Marshal()} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chown(path, 60001, 60001); err != nil {
			t.Fatal(err)
		}
	}
}
