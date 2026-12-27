package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"gopkg.in/yaml.v3"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/databasetest/objecttest"
	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func compiledSSHConfig(t *testing.T) *config.Config {
	t.Helper()
	cfg := compiledServiceConfig(t)
	if os.Getenv("TEST_POSTGRES_DSN") != "" {
		cfg.Database = config.DatabaseConfig{Driver: config.DatabaseDriverPostgres, DSN: databasetest.PostgresDSN(t)}
	}
	return cfg
}

func TestCompiledSSHGatewaySelection(t *testing.T) {
	cfg := compiledSSHConfig(t)
	if err := yaml.Unmarshal([]byte("plugins: {ssh-gateway: {enabled: true, listen: invalid}}"), cfg); err != nil {
		t.Fatal(err)
	}
	services, _ := openConfiguredServices(t, cfg)
	core, err := startInstallationServices(t.Context(), cfg, services)
	if core != nil {
		t.Cleanup(func() {
			if err := core.close(context.WithoutCancel(t.Context())); err != nil {
				t.Error(err)
			}
		})
	}
	if plugintest.Selected("ssh-gateway") {
		if err == nil || !strings.Contains(err.Error(), "plugins.ssh-gateway.listen") {
			t.Fatalf("invalid SSH configuration accepted: %v", err)
		}
	} else if err != nil || core == nil {
		t.Fatalf("removed gateway affected the product: %v", err)
	}
}

// Exercise the compiled feature with the identity store, real sandbox leases
// and an isolated SSH upstream. No optional plugin import survives pruning.
func TestSSHGatewayEndToEndThroughSandboxService(t *testing.T) {
	plugintest.Requires(t, "ssh-gateway")
	cfg := compiledSSHConfig(t)
	gw := startCompiledSSHGateway(t, cfg, nil)
	gw.access.checkTools(t)
	keys := gw.core.Identity.Service.SSHKeys

	cli := gw.connect(t)
	if err := keys.Delete(t.Context(), "alice", gw.keyID); err != nil {
		t.Fatal(err)
	}
	gw.assertDisconnected(t, cli, "key revocation")
	gw.assertDenied(t, "deleted key reconnected")

	if _, err := keys.Add(t.Context(), "alice", "laptop", gw.publicKey); err != nil {
		t.Fatal(err)
	}
	live := &config.Config{}
	if err := yaml.Unmarshal([]byte(gw.section+"    admins_only: true\n"), live); err != nil {
		t.Fatal(err)
	}
	config.StoreConfig(live)
	gw.assertDenied(t, "live admin restriction ignored")
	if info := gw.access.status(t); !info.Enabled || !info.AdminsOnly || info.Allowed || !info.HasKey {
		t.Fatalf("status ignored live admin restriction: %+v", info)
	}
	config.StoreConfig(cfg)

	cli = gw.connect(t)
	if _, err := cli.NewSession(); err != nil {
		t.Fatal(err)
	}
	gw.stop(t)
	if gw.access.status(t).Enabled || gw.project.sandboxes.ExternalSessions(gw.sandboxID) != 0 {
		t.Fatal("stop returned before unpublishing and releasing SSH")
	}
	gw.assertDisconnected(t, cli, "shutdown")
	if conn, err := net.DialTimeout("tcp", gw.addr, time.Second); err == nil {
		_ = conn.Close()
		t.Fatal("stopped listener still accepts connections")
	}
}

type compiledSSHGateway struct {
	core      *installationServices
	project   *projectServices
	sandboxID uint
	access    sandboxAccess
	addr      string
	section   string
	client    *ssh.ClientConfig
	keyID     uint
	publicKey string
}

func startCompiledSSHGateway(t *testing.T, cfg *config.Config, guest *sshTestGuest) *compiledSSHGateway {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	port := ln.Addr().(*net.TCPAddr).Port
	t.Cleanup(func() { _ = ln.Close() })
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
	previous := config.GetConfig()
	t.Cleanup(func() { config.StoreConfig(previous) })
	config.StoreConfig(cfg)

	core := openPreviewInstallation(t, cfg)
	project, access := openSSHSandbox(t, core, cfg, guest)
	id := access.sandbox.ID
	access.checkOffline(t)
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	line := string(ssh.MarshalAuthorizedKey(signer.PublicKey()))
	stored, err := core.Identity.Service.SSHKeys.Add(t.Context(), "alice", "laptop", line)
	if err != nil {
		t.Fatal(err)
	}

	gw := &compiledSSHGateway{
		core: core, project: project, access: access, sandboxID: id, addr: addr, section: section, keyID: stored.ID, publicKey: line,
		client: &ssh.ClientConfig{
			User: fmt.Sprintf("sbx-%d", id), Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)},
			HostKeyCallback: ssh.FixedHostKey(host.PublicKey()), Timeout: 5 * time.Second,
		},
	}
	ctx := context.WithValue(t.Context(), lifecycle.ListenerKey(addr), ln)
	if err := core.features.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { gw.stop(t) })
	info := access.status(t)
	if !info.Enabled || !info.Allowed || !info.HasKey || info.Port != port || info.HostKeyFingerprint != ssh.FingerprintSHA256(host.PublicKey()) {
		t.Fatalf("published endpoint: %+v", info)
	}
	return gw
}

type sshTestGuest struct {
	client *gateway.GatewayClient
	id     string
}

func openSSHSandbox(t *testing.T, core *installationServices, cfg *config.Config, guest *sshTestGuest) (*projectServices, sandboxAccess) {
	t.Helper()
	var project *projectServices
	if guest == nil {
		fg := sandboxtest.New(t)
		project = openPreviewTestProject(t, core, fg)
		guest = &sshTestGuest{id: sandboxtest.LocalID("project-sandbox")}
		seedSSHGuest(t, fg, guest.id)
	} else {
		project = openTestProject(t, core, guest.client, nil)
	}
	runtime := project.httpRuntime(cfg, lifecycle.NewCoordinator(shutdownHTTPTimeout), core.Identity.Service.SSHKeys)
	router, err := core.Http.Router(runtime)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	db := core.Storage.DB
	row := sandboxschema.Sandbox{
		ProjectID: "project", ProjectOwner: "alice", Name: guest.id,
		Status: sandboxstate.SandboxStatusRunning, Token: "project-token", SupportsACP: true, SupportsIDE: true,
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	host := &sandboxTestServer{core: core, server: server, sandbox: row}
	return project, sandboxAccess{host, host.login(t, "alice")}
}

func (gw *compiledSSHGateway) stop(t *testing.T) {
	t.Helper()
	if err := gw.core.features.Stop(context.WithoutCancel(t.Context())); err != nil {
		t.Fatal(err)
	}
}

func (gw *compiledSSHGateway) connect(t *testing.T) *ssh.Client {
	t.Helper()
	cli, err := ssh.Dial("tcp", gw.addr, gw.client)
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
	sandboxtest.WaitFor(t, "external session", func() bool { return gw.project.sandboxes.ExternalSessions(gw.sandboxID) == 1 })
	return cli
}

func (gw *compiledSSHGateway) assertDenied(t *testing.T, why string) {
	t.Helper()
	cli, err := ssh.Dial("tcp", gw.addr, gw.client)
	if err == nil {
		_ = cli.Close()
		t.Fatal(why)
	}
	if !strings.Contains(err.Error(), "unable to authenticate") {
		t.Fatalf("%s: %v", why, err)
	}
}

func (gw *compiledSSHGateway) assertDisconnected(t *testing.T, cli *ssh.Client, why string) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		_ = cli.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s did not disconnect the IDE", why)
	}
	sandboxtest.WaitFor(t, "released", func() bool { return gw.project.sandboxes.ExternalSessions(gw.sandboxID) == 0 })
	persisted, err := gw.project.sandboxes.Get(gw.sandboxID)
	if err != nil || len(persisted.WorkspaceLeases.External) != 0 {
		t.Fatalf("%s left an active lease: %v", why, err)
	}
}

func seedSSHGuest(t *testing.T, fg *sandboxtest.FakeGateway, id string) {
	t.Helper()
	ide := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, r.URL.Path, "?folder=", r.URL.Query().Get("folder"))
	}))
	t.Cleanup(ide.Close)
	fg.Seed(id)
	fg.SetEndpoints(id, map[string]string{
		"session": ide.Listener.Addr().String(),
	})
	fg.ServeIDE(id, ide.Listener.Addr().String())
	fg.ServeSSH(t, id, &ssh.ServerConfig{NoClientAuth: true})
}
