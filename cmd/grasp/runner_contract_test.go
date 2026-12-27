package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

func TestNoMachineRegistration(t *testing.T) {
	var app atomic.Pointer[http.Handler]
	public := http.NotFoundHandler()
	app.Store(&public)
	handler := publicHandler(&app)
	for _, path := range []string{"/_grasp/runtime", "/_grasp/runner", link.RegistrationPath} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Upgrade", "websocket")
		req.Header.Set("Connection", "Upgrade")
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Fatal("registration intercepted", path, w.Code)
		}
	}
}

// Run independent Server clients and public listeners against the real pool
// router. The parent checks the Runner UID's sockets throughout this test.
func TestPoolTraffic(t *testing.T) {
	url := os.Getenv("TEST_RUNNER_CONTROL")
	if url == "" {
		t.Skip("run test-runner-registration.sh")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	var registrations atomic.Int32
	var clients []*gateway.GatewayClient
	for count := 1; count <= 3; count++ {
		var app atomic.Pointer[http.Handler]
		fallback := http.NotFoundHandler()
		app.Store(&fallback)
		public := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Upgrade") != "" {
				registrations.Add(1)
			}
			publicHandler(&app).ServeHTTP(w, r)
		}))
		t.Cleanup(public.Close)
		g, err := gateway.NewConfiguredGatewayClient(config.SandboxConfig{Pools: []config.PoolConfig{{ID: "local", ControlURL: url, APIKey: os.Getenv("TEST_POOL_KEY")}}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = g.Close() })
		clients = append(clients, g)
		for i, client := range clients {
			checkTraffic(t, ctx, client, fmt.Sprintf("/%d/server-%d", count, i+1))
		}
		if registrations.Load() != 0 {
			t.Fatal("Server received a registration")
		}
		t.Logf("servers=%d registrations=0 offline=%t", count, os.Getenv("TEST_OFFLINE") != "")
	}
}

func checkTraffic(t *testing.T, ctx context.Context, g *gateway.GatewayClient, path string) {
	t.Helper()
	id := os.Getenv("TEST_GUEST_ID")
	status, err := g.LiveStatus(ctx, id)
	sb, getErr := g.Get(ctx, id)
	if getErr != nil {
		t.Fatal(getErr)
	}
	if os.Getenv("TEST_OFFLINE") != "" {
		if !errors.Is(err, link.ErrOffline) || !sb.RuntimeOffline || sb.Status != "creating" || len(sb.Endpoints) != 0 {
			t.Fatal("disconnected Runner ready", status, err)
		}
		return
	}
	if err != nil || status != "running" || sb.RuntimeOffline {
		t.Fatal("Runner not ready", status, err)
	}
	if len(sb.Endpoints) != 3 || sb.Endpoint("session") == "" || sb.Endpoint("ide") == "" || sb.Endpoint("cdp") == "" ||
		sb.Endpoint("ssh") != "" || sb.Endpoint("novnc") != "" {
		t.Fatalf("expected only session, IDE and CDP adapters, got %v", sb.Endpoints)
	}
	m := gateway.NewManager(g, gateway.ManagerOptions{InstallationID: "registration-test", DataPlanePassword: func(string) string { return "synthetic" }})
	handle, err := m.Attach(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	activity, err := handle.ProbeActivity(ctx)
	if err != nil || !activity.Model {
		t.Fatal("activity", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+sb.Endpoint("session")+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != 200 || string(data) != "received "+path {
		t.Fatalf("session reply %q %v", data, err)
	}
	t.Logf("sent %s, got %s", path, data)
}
