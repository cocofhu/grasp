package sshgateway

import (
	"bufio"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/cocofhu/grasp/internal/databasetest/objecttest"
	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/kernel/registry"
	identityapi "github.com/cocofhu/grasp/plugins/identity/accounts/api"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
	"github.com/cocofhu/grasp/plugins/sandbox/api/sshaccess"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	gatewayapi "github.com/cocofhu/grasp/plugins/ssh-gateway/api"
	"github.com/cocofhu/grasp/plugins/ssh-gateway/settings"
	sshgateway "github.com/cocofhu/grasp/plugins/ssh-gateway/ssh"
)

type testKeys struct {
	identityapi.SSHKeyAuthorizer
	revoke func(string)
}

func (k *testKeys) SetRevokeHook(fn func(string)) { k.revoke = fn }

func registerGateway(t *testing.T, cfg settings.Config, in Inputs) (*registry.Host, gatewayapi.Gateway) {
	t.Helper()
	host := registry.NewConfiguredHost(func(name string, dst any) error {
		if name != "ssh-gateway" {
			t.Fatalf("wrong config section %s", name)
		}
		*dst.(*settings.Config) = cfg
		return nil
	})
	out, err := registry.Register(host, "ssh-gateway", in, Register)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := host.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	if out.Gateway.Info() != nil {
		t.Fatal("published SSH endpoint during registration")
	}
	return host, out.Gateway
}

func testListen(t *testing.T, addr string) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln
}

func TestStartSSHGateway(t *testing.T) {
	ln := testListen(t, "127.0.0.1:0")
	addr := ln.Addr().String()
	ctx := t.Context()
	cfg := settings.Config{Listen: addr}
	host, gateway := registerGateway(t, cfg, Inputs{})
	if err := host.Start(ctx); err != nil || gateway.Info() != nil {
		t.Fatalf("disabled gateway must not start: %v", err)
	}
	busy := ln
	keys := new(testKeys)
	in := Inputs{Keys: keys, Sessions: func() sshaccess.Sessions { return struct{ sshaccess.Sessions }{} }}
	cfg = settings.Config{
		Enabled: true, Listen: addr, PublicHost: "ssh.example.com", PublicPort: 2222,
		HostKeyPath: objecttest.SSHKey(t), MaxConns: 5, MaxConnsPerSandbox: 2, AdminsOnly: true,
	}
	host, gateway = registerGateway(t, cfg, in)
	if err := host.Start(ctx); err == nil || !strings.Contains(err.Error(), "bind") || gateway.Info() != nil || keys.revoke != nil {
		t.Fatalf("an occupied port must fail startup cleanly: %v", err)
	}
	bad := cfg
	bad.HostKeyPath = filepath.Join(t.TempDir(), "missing")
	host, gateway = registerGateway(t, bad, in)
	if err := host.Start(ctx); !errors.Is(err, os.ErrNotExist) || gateway.Info() != nil || keys.revoke != nil {
		t.Fatalf("an unusable host key path must fail startup: %v", err)
	}
	data, err := os.ReadFile(cfg.HostKeyPath)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.ParsePrivateKey(data)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if i != 0 {
			busy = testListen(t, "127.0.0.1:0")
			addr = busy.Addr().String()
			cfg.Listen = addr
		}
		host, gateway = registerGateway(t, cfg, in)
		if err := host.Start(context.WithValue(ctx, lifecycle.ListenerKey(addr), busy)); err != nil {
			t.Fatal(err)
		}
		info := gateway.Info()
		if info == nil || info.PublicHost != "ssh.example.com" || info.PublicPort != 2222 || !info.AdminsOnly ||
			info.HostKeyFingerprint != ssh.FingerprintSHA256(key.PublicKey()) || keys.revoke == nil {
			t.Fatalf("info = %+v", info)
		}
		keys.revoke("unused")
		conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		reader := bufio.NewReader(conn)
		if line, err := reader.ReadString('\n'); err != nil || !strings.HasPrefix(line, "SSH-2.0-GraspGateway") {
			t.Fatalf("gateway banner: %q %v", line, err)
		}
		stopped := make(chan error, 1)
		go func() { stopped <- host.Stop(ctx) }()
		select {
		case err := <-stopped:
			if err != nil || gateway.Info() != nil || keys.revoke != nil {
				t.Fatalf("unclean stop: %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("stop blocked on incomplete handshake")
		}
		if _, err := reader.ReadByte(); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("pending handshake survived stop: %v", err)
		}
	}
	testListen(t, addr)
}

func TestGatewayRollback(t *testing.T) {
	ln := testListen(t, "127.0.0.1:0")
	addr := ln.Addr().String()
	cfg := settings.Config{Enabled: true, Listen: addr, HostKeyPath: objecttest.SSHKey(t)}
	keys := new(testKeys)
	in := Inputs{Keys: keys, Sessions: func() sshaccess.Sessions { return nil }}
	host, _ := registerGateway(t, cfg, in)
	if err := host.Start(t.Context()); err == nil || keys.revoke != nil {
		t.Fatal("started before project recovery")
	}
	in.Sessions = func() sshaccess.Sessions { return struct{ sshaccess.Sessions }{} }
	host, gateway := registerGateway(t, cfg, in)
	failure := errors.New("next feature failed")
	_, err := registry.Register(host, "later", struct{}{}, func(env registry.Env, in struct{}) (struct{}, error) {
		env.OnStart(func(context.Context) (lifecycle.Stop, error) { return nil, failure })
		return in, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := host.Start(context.WithValue(t.Context(), lifecycle.ListenerKey(addr), ln)); !errors.Is(err, failure) || gateway.Info() != nil || keys.revoke != nil {
		t.Fatalf("failed to roll back SSH listener: %v", err)
	}
	testListen(t, addr)
}

type sshAuditLog []auditapi.Record

func (l *sshAuditLog) Record(event auditapi.Record) {
	*l = append(*l, event)
}

func TestProjectSSHAuditRequiresProjectOwner(t *testing.T) {
	var events sshAuditLog
	row := &sandboxrecord.Resident{ProjectOwner: "alice"}
	connected := projectSSHAudit(func(user string, _ uint) error {
		if !row.OwnedBy(user) {
			return errors.New("not owner")
		}
		return nil
	}, &events)
	alice := sshgateway.Identity{Username: "alice"}
	connected(alice, 1)
	row.ProjectID = ""
	connected(alice, 2)
	row.ProjectID = "shop"
	connected(sshgateway.Identity{Username: "bob"}, 3)
	connected(alice, 4)
	if len(events) != 1 || events[0].Actor.Username != "alice" || events[0].ResourceID != "4" {
		t.Fatalf("project SSH events: %+v", events)
	}
}
