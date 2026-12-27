package gateway

import (
	"context"
	"errors"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/cocofhu/grasp/link"
)

func TestSSHUsesStoredPoolAndLaunch(t *testing.T) {
	const token = "test-sandbox-token"
	auth := startAuthServer(t, token, nil)
	guest := sshTestSandbox(t, auth.addr)
	pool := guest.mgr.gw
	other := offlinePool(t)
	other.pools[pool.id] = pool
	mgr := NewManager(other, ManagerOptions{InstallationID: testInstallationID})
	sb, err := mgr.AttachWithToken(t.Context(), guest.ID, token)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []sshHost{
		{guest.ID, ""}, {guest.ID, "old"}, {"sb-one", guest.runtimeBinding},
		{localID("another"), guest.runtimeBinding}, {qualifiedGatewayID("missing", "sb-one"), guest.runtimeBinding},
		{qualifiedGatewayID(other.id, "sb-one"), guest.runtimeBinding},
	} {
		stale := *sb
		stale.ID, stale.runtimeBinding = bad.id, bad.binding
		if conn, err := stale.DialSSH(t.Context()); err == nil {
			_ = conn.Close()
			t.Fatalf("accepted stale route %v", bad)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	conn, err := sb.DialSSH(ctx)
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if err := conn.Limit(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	session, err := conn.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()
	pool.bridge.observeList(pool.bridge.begin(), map[string]string{"sb-one": guest.runtimeBinding})
	if err := session.Run("true"); err != nil {
		t.Fatalf("same binding lost connection: %v", err)
	}
	pool.bridge.observe(pool.bridge.begin(), "sb-one", "replacement")
	done := make(chan struct{})
	go func() { _ = conn.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("replaced launch kept its SSH connection")
	}
	if _, err := sb.DialSSH(t.Context()); !errors.Is(err, errObservationChanged) {
		t.Fatalf("retired handle opened another connection: %v", err)
	}
}

func TestSSHShutdownInterruptsPendingUpgrade(t *testing.T) {
	checkPendingUpgradeShutdown(t, link.Target{Service: link.SSH})
}

func TestInteractiveShutdownInterruptsPendingUpgrade(t *testing.T) {
	checkPendingUpgradeShutdown(t, link.Target{Service: link.IDE})
	checkPendingUpgradeShutdown(t, link.Target{Service: link.Terminal})
}

func checkPendingUpgradeShutdown(t *testing.T, target link.Target) {
	t.Helper()
	g, control := testPool(t, "local")
	started := make(chan struct{})
	control.Config.Handler = http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	})
	control.Start()
	g.bridge.observe(g.bridge.begin(), "guest", "first")
	done := make(chan error, 1)
	go func() {
		_, err := g.openRuntime(t.Context(), localID("guest"), "first", target)
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("no stream request")
	}
	closed := make(chan struct{})
	go func() { _ = g.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown blocked on pending upgrade")
	}
	if err := <-done; err == nil {
		t.Fatal("upgrade succeeded after shutdown")
	}
	if _, err := g.openRuntime(t.Context(), localID("guest"), "first", target); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("reopened after shutdown: %v", err)
	}
}

func TestInteractiveServicesUseStoredPoolAndLaunch(t *testing.T) {
	pool, guest, _ := runnerFixture(t)
	other, server := testPool(t, "sibling")
	server.Start()
	server.Close()
	other.pools[pool.id] = pool
	m := NewManager(other, ManagerOptions{InstallationID: testInstallationID})
	id := qualifiedGatewayID(pool.id, guest.Instance)
	record, err := other.Inspect(t.Context(), id)
	if err != nil || len(record.Endpoints) != 0 {
		t.Fatal("inspect should need no listeners", err)
	}
	record.WorkspaceDir = "/root/workspace"
	sb, err := m.sandboxFromGW(record)
	if err != nil || sb.IDE == nil {
		t.Fatal("no editor on the registered guest", err)
	}
	dials := map[link.Service]func(context.Context) (net.Conn, error){
		link.IDE: sb.IDE, link.Terminal: sb.sshCredentials(link.Terminal).open,
	}
	for service, dial := range dials {
		c, err := dial(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		assertServiceReply(t, c, link.Target{Service: service})
	}
	for _, stale := range []sshHost{
		{qualifiedGatewayID(other.id, guest.Instance), guest.Binding()},
		{qualifiedGatewayID(pool.id, "another"), guest.Binding()},
		{id, "previous"},
	} {
		invalid := *record
		invalid.ID, invalid.RuntimeBinding = stale.id, stale.binding
		handle, err := m.sandboxFromGW(&invalid)
		if err != nil {
			t.Fatal(err)
		}
		for _, dial := range []func(context.Context) (net.Conn, error){handle.IDE, handle.sshCredentials(link.Terminal).open} {
			if c, err := dial(t.Context()); err == nil {
				_ = c.Close()
				t.Fatal("opened an unbound route", stale)
			}
		}
	}
	record.RunnerOnline = false
	record.Endpoints = map[string]string{"ide": "127.0.0.1:8744"}
	if offline, err := m.sandboxFromGW(record); err != nil || offline.IDE != nil {
		t.Fatal("address made an offline editor available", err)
	}
	pool.bridge.observe(pool.bridge.begin(), guest.Instance, "replacement")
	for service, dial := range dials {
		if _, err := dial(t.Context()); !errors.Is(err, errObservationChanged) {
			t.Fatalf("retired launch still serves %v: %v", service, err)
		}
	}
}
