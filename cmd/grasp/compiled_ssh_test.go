package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"gopkg.in/yaml.v3"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/internal/databasetest/objecttest"
	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/plugins/identity/accounts/authtest"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestCompiledSSHGatewaySelection(t *testing.T) {
	cfg := compiledServiceConfig(t)
	if err := yaml.Unmarshal([]byte("plugins: {ssh-gateway: {enabled: true, listen: invalid}}"), cfg); err != nil {
		t.Fatal(err)
	}
	services, _ := openConfiguredServices(t, cfg)
	core, err := startInstallationServices(t.Context(), cfg, services)
	if core != nil {
		defer core.close(context.Background())
	}
	if plugintest.Selected("ssh-gateway") {
		if err == nil || !strings.Contains(err.Error(), "plugins.ssh-gateway.listen") {
			t.Fatalf("invalid SSH configuration accepted: %v", err)
		}
	} else if err != nil || core.Http.Handlers.SSHGateway != nil {
		t.Fatalf("removed gateway affected the product: %v", err)
	}
}

// Exercise the compiled feature with the identity store, real sandbox leases
// and an isolated SSH upstream. No optional plugin import survives pruning.
func TestSSHGatewayEndToEndThroughSandboxService(t *testing.T) {
	plugintest.Requires(t, "ssh-gateway")
	cfg := compiledServiceConfig(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	hostKey := objecttest.SSHKey(t)
	data, err := os.ReadFile(hostKey)
	if err != nil {
		t.Fatal(err)
	}
	host, err := ssh.ParsePrivateKey(data)
	if err != nil {
		t.Fatal(err)
	}
	section := fmt.Sprintf("plugins:\n  ssh-gateway:\n    enabled: true\n    listen: %s\n    host_key_path: %s\n", addr, hostKey)
	if err := yaml.Unmarshal([]byte(section), cfg); err != nil {
		t.Fatal(err)
	}
	defer config.StoreConfig(config.GetConfig())
	config.StoreConfig(cfg)
	core := openPreviewInstallation(t, cfg)
	fg := sandboxtest.New(t)
	project := openPreviewTestProject(t, core, fg)
	if _, err := core.Http.Router(project.httpRuntime(cfg, lifecycle.NewCoordinator(shutdownHTTPTimeout), core.Identity.Service.SSHKeys)); err != nil {
		t.Fatal(err)
	}
	db := core.Storage.DB
	row := sandboxschema.Sandbox{ProjectID: "project", ProjectOwner: "alice", Name: sandboxtest.LocalID("project-sandbox"), Status: sandboxstate.SandboxStatusRunning, Token: "project-token", SupportsACP: true}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	fg.Seed(row.Name)
	fg.SetEndpoints(row.Name, map[string]string{"session": "127.0.0.1:34567", "ssh": sandboxtest.StartEchoSSHD(t, &ssh.ServerConfig{NoClientAuth: true})})
	authtest.SeedAccount(t, db, "alice", "fixture-password", false)
	keys := core.Identity.Service.SSHKeys
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := ssh.NewSignerFromKey(priv)
	line := string(ssh.MarshalAuthorizedKey(signer.PublicKey()))
	stored, err := keys.Add(t.Context(), "alice", "laptop", line)
	if err != nil {
		t.Fatal(err)
	}
	if err := core.features.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	stop := func() {
		if err := core.features.Stop(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(stop)
	gateway := core.Http.Handlers.SSHGateway
	if info := gateway.Info(); info == nil || info.PublicPort != port || info.HostKeyFingerprint != ssh.FingerprintSHA256(host.PublicKey()) {
		t.Fatalf("published endpoint: %+v", info)
	}
	dial := func() (*ssh.Client, error) {
		return ssh.Dial("tcp", addr, &ssh.ClientConfig{
			User: fmt.Sprintf("sbx-%d", row.ID), Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)},
			HostKeyCallback: ssh.FixedHostKey(host.PublicKey()), Timeout: 5 * time.Second,
		})
	}
	connect := func() *ssh.Client {
		t.Helper()
		cli, err := dial()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cli.Close() })
		sess, err := cli.NewSession()
		if err != nil {
			t.Fatal(err)
		}
		out, err := sess.Output("uname -a")
		if err != nil || string(out) != "sandbox:uname -a" {
			t.Fatalf("exec through the gateway = %q %v", out, err)
		}
		sandboxtest.WaitFor(t, "external session", func() bool { return project.sandboxes.ExternalSessions(row.ID) == 1 })
		return cli
	}
	disconnected := func(cli *ssh.Client, why string) {
		t.Helper()
		done := make(chan error, 1)
		go func() { done <- cli.Wait() }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s did not disconnect the IDE", why)
		}
		sandboxtest.WaitFor(t, "released", func() bool { return project.sandboxes.ExternalSessions(row.ID) == 0 })
		persisted, err := project.sandboxes.Get(row.ID)
		if err != nil || len(persisted.WorkspaceLeases.External) != 0 {
			t.Fatalf("%s left an active lease: %v", why, err)
		}
	}

	cli := connect()
	if err := keys.Delete(t.Context(), "alice", stored.ID); err != nil {
		t.Fatal(err)
	}
	disconnected(cli, "key revocation")
	if _, err := dial(); err == nil || !strings.Contains(err.Error(), "unable to authenticate") {
		t.Fatalf("deleted key reconnected: %v", err)
	}
	if _, err := keys.Add(t.Context(), "alice", "laptop", line); err != nil {
		t.Fatal(err)
	}
	live := &config.Config{}
	if err := yaml.Unmarshal([]byte(section+"    admins_only: true\n"), live); err != nil {
		t.Fatal(err)
	}
	config.StoreConfig(live)
	if _, err := dial(); err == nil || !strings.Contains(err.Error(), "unable to authenticate") {
		t.Fatalf("live admin restriction ignored: %v", err)
	}
	config.StoreConfig(cfg)
	cli = connect()
	if _, err := cli.NewSession(); err != nil {
		t.Fatal(err)
	}
	stop()
	if gateway.Info() != nil || project.sandboxes.ExternalSessions(row.ID) != 0 {
		t.Fatal("stop returned before unpublishing and releasing SSH")
	}
	disconnected(cli, "shutdown")
	if conn, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		_ = conn.Close()
		t.Fatal("stopped listener still accepts connections")
	}
}
