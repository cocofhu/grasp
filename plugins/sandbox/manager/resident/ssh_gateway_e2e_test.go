package resident

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest/objecttest"
	identity "github.com/cocofhu/grasp/plugins/identity/accounts"
	identityapi "github.com/cocofhu/grasp/plugins/identity/accounts/api"
	"github.com/cocofhu/grasp/plugins/identity/accounts/api/sshkey"
	"github.com/cocofhu/grasp/plugins/identity/accounts/authtest"
	identityconfig "github.com/cocofhu/grasp/plugins/identity/settings"
	sshgateway "github.com/cocofhu/grasp/plugins/sandbox/ssh"
)

// startEchoSSHD answers every exec with "sandbox:<command>".
func startEchoSSHD(t *testing.T, cfg *ssh.ServerConfig) string {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	host, _ := ssh.NewSignerFromKey(priv)
	cfg.AddHostKey(host)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				sconn, chans, reqs, err := ssh.NewServerConn(nc, cfg)
				if err != nil {
					return
				}
				defer func() { _ = sconn.Close() }()
				go ssh.DiscardRequests(reqs)
				for nch := range chans {
					ch, reqs, err := nch.Accept()
					if err != nil {
						continue
					}
					go serveEchoChannel(ch, reqs)
				}
			}()
		}
	}()
	return ln.Addr().String()
}

func serveEchoChannel(ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer func() { _ = ch.Close() }()
	for req := range reqs {
		if req.Type != "exec" {
			_ = req.Reply(true, nil)
			continue
		}
		var p struct{ Command string }
		_ = ssh.Unmarshal(req.Payload, &p)
		_ = req.Reply(true, nil)
		_, _ = fmt.Fprintf(ch, "sandbox:%s", p.Command)
		_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
		return
	}
}

type testSSHKeyAuthorizer struct {
	keys identityapi.SSHKeyAuthorizer
}

func (a testSSHKeyAuthorizer) AuthorizeKey(key ssh.PublicKey) (sshgateway.Identity, error) {
	who, err := a.keys.AuthorizeSSHKey(context.Background(), ssh.FingerprintSHA256(key), sshkey.Canonical(key))
	return sshgateway.Identity(who), err
}

func (f *stopFixture) attachEchoSSHD(t *testing.T) {
	t.Helper()
	row := f.recovery(t)
	gw, err := f.sbx.mgr.Gateway().Get(context.Background(), row.Name)
	if err != nil {
		t.Fatal(err)
	}
	endpoints := map[string]string{}
	for k, v := range gw.Endpoints {
		endpoints[k] = v
	}
	endpoints["ssh"] = startEchoSSHD(t, &ssh.ServerConfig{NoClientAuth: true})
	f.fg.SetEndpoints(row.Name, endpoints)
}

func TestSSHGatewayEndToEndThroughSandboxService(t *testing.T) {
	f := newStopFixture(t)
	row := f.recovery(t)
	f.attachEchoSSHD(t)

	cfg := &identityconfig.Config{}
	authtest.SeedAccount(t, f.db, "alice", "fixture-password", false)
	keys := identity.NewSSHKeys(f.db, func() *identityconfig.Config { return cfg })
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := ssh.NewSignerFromKey(priv)
	stored, err := keys.Add(context.Background(), "alice", "laptop", string(ssh.MarshalAuthorizedKey(signer.PublicKey())))
	if err != nil {
		t.Fatal(err)
	}

	srv, err := sshgateway.New(sshgateway.Options{HostKeyPath: objecttest.SSHKey(t)}, testSSHKeyAuthorizer{keys: keys}, f.sbx)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	keys.SetRevokeHook(func(fp string) { srv.DisconnectFingerprint(fp) })
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ln) }()

	cli, err := ssh.Dial("tcp", ln.Addr().String(), &ssh.ClientConfig{
		User: fmt.Sprintf("sbx-%d", row.ID), Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), Timeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	sess, err := cli.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	out, err := sess.Output("uname -a")
	if err != nil || string(out) != "sandbox:uname -a" {
		t.Fatalf("exec through the gateway = %q %v", out, err)
	}

	waitFor(t, "external session", func() bool { return f.sbx.ExternalSessions(row.ID) == 1 })
	if err := keys.Delete(context.Background(), "alice", stored.ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cli.Wait() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("deleting the key did not disconnect the IDE")
	}
	waitFor(t, "released", func() bool { return f.sbx.ExternalSessions(row.ID) == 0 })
	if len(f.recovery(t).WorkspaceLeases.External) != 0 {
		t.Fatal("key revocation left an active lease")
	}

	if _, err := ssh.Dial("tcp", ln.Addr().String(), &ssh.ClientConfig{
		User: fmt.Sprintf("sbx-%d", row.ID), Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), Timeout: 5 * time.Second,
	}); err == nil || !strings.Contains(err.Error(), "unable to authenticate") {
		t.Fatalf("deleted key reconnected: %v", err)
	}
}

func TestSSHLeaseLossClosesForwardBeforePeerArchive(t *testing.T) {
	f := newStopFixture(t)
	f.attachEchoSSHD(t)
	peer := newSandboxService(t, f.db, &dockerState{})
	peer.mgr = f.sbx.mgr
	peer.SetBackupStore(f.store)
	id := f.recovery(t).ID
	const name = "test:fail-ssh-renewal"
	var reject atomic.Bool
	if err := f.db.Callback().Update().Before("gorm:update").Register(name, func(tx *gorm.DB) {
		if tx.Statement.Table == "sandboxes" && reject.CompareAndSwap(true, false) {
			_ = tx.AddError(errors.New("lease renewal unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.db.Callback().Update().Remove(name) })
	lease, err := f.sbx.acquireSSH(t.Context(), "alice", id, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Release()
	session, requests, err := lease.OpenChannel("session", nil)
	if err != nil {
		t.Fatal(err)
	}
	go ssh.DiscardRequests(requests)
	if err := peer.PrepareInstallationMaintenance(t.Context()); err == nil || f.exec.archives != 0 {
		t.Fatal("archive started while the forward was live")
	}
	reject.Store(true)
	done := make(chan struct{})
	go func() { _ = lease.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("forward survived lease loss")
	}
	if reject.Load() {
		t.Fatal("renewal never attempted")
	}
	if _, err := session.SendRequest("exec", true, ssh.Marshal(struct{ Command string }{"write-after-loss"})); err == nil {
		t.Fatal("existing channel accepted a write after lease loss")
	}
	if _, _, err := lease.OpenChannel("session", nil); err == nil {
		t.Fatal("stale forward opened a new channel")
	}
	// As with a stalled gateway, no release callback has run on the owner.
	// Wait for the database lease to expire before attempting maintenance.
	waitFor(t, "external lease expiry", func() bool {
		row, err := peer.Get(id)
		return err == nil && len(row.WorkspaceLeases.External) == 0
	})
	if err := peer.PrepareInstallationMaintenance(t.Context()); err != nil {
		t.Fatal(err)
	}
	lease.Release()
	if f.exec.archives != 1 || f.sbx.ExternalSessions(id) != 0 {
		t.Fatalf("archives=%d sessions=%d", f.exec.archives, f.sbx.ExternalSessions(id))
	}
}
