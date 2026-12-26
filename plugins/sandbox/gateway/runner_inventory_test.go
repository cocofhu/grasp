package gateway

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	"github.com/cocofhu/grasp/plugins/sandbox/settings"
)

func TestInventoryReleasesDeletedGuestsOnlyAfterCompleteObservation(t *testing.T) {
	g := poolClient(t)
	public := httptest.NewServer(g.WithMachineLinks(http.NotFoundHandler()))
	t.Cleanup(public.Close)
	origins := []string{public.URL}
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	t.Cleanup(cancel)
	runner := link.Agent{Pool: g.id, Key: g.apiKey}
	var current atomic.Pointer[link.Agent]
	var malformed atomic.Bool
	api := inventoryTestHandler(g, &current, &malformed)
	go func() {
		_ = runner.Run(ctx, origins, func(_ context.Context, l net.Listener) { _ = http.Serve(l, api) }, nil)
	}()
	if err := g.WaitTransportReady(ctx); err != nil {
		t.Fatal(err)
	}
	wait := func(ok func() bool) {
		for !ok() {
			select {
			case <-ctx.Done():
				t.Fatal("timeout")
			case <-time.After(5 * time.Millisecond):
			}
		}
	}
	count := func() int { g.bridge.mu.Lock(); defer g.bridge.mu.Unlock(); return len(g.bridge.listeners) }
	var removed []string
	for i := range 3 {
		name := fmt.Sprintf("guest%d", i)
		guest := &link.Agent{Pool: g.id, Instance: name, Key: link.Issue(g.apiKey, g.id, name)}
		current.Store(guest)
		cycle, stop := context.WithCancel(ctx)
		t.Cleanup(stop)
		go func() { _ = guest.Run(cycle, origins, serveTestGuest, nil) }()
		wait(func() bool { return g.guests.Connected(guest.Binding()) })
		id := qualifiedGatewayID(g.id, name)
		if list, err := g.List(ctx); err != nil || len(list) != 1 || count() != 0 || len(list[0].Endpoints) != 0 {
			t.Fatal("listing allocated local ports", err)
		}
		sb, err := g.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		assertNamedService(t, sb.Endpoint("ssh"), link.Target{Service: link.SSH})
		removed = append(removed, sb.Endpoint("ssh"))
		stop()
		wait(func() bool { return !g.guests.Connected(guest.Binding()) })
		checkInventoryRetirement(t, ctx, g, &current, &malformed, id, count)
	}
	for _, addr := range removed {
		if c, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
			_ = c.Close()
			t.Error("retired guest still listening")
		}
	}
}

func TestHealthyRunnerRemainsAvailableWithOfflineSibling(t *testing.T) {
	cfg := settings.SandboxConfig{Runners: []settings.RunnerConfig{{ID: "default", APIKey: rand.Text() + rand.Text()}, {ID: "offline", APIKey: rand.Text() + rand.Text()}}, DefaultRunner: "default"}
	g, err := registrationFixture(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = g.Close() }()
	public := httptest.NewServer(g.WithMachineLinks(http.NotFoundHandler()))
	defer public.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	runner := link.Agent{Pool: g.id, Key: g.apiKey}
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/capabilities":
			_ = json.NewEncoder(w).Encode(GatewayInfo{Driver: "docker"})
		case "/api/v1/sandboxes":
			_ = json.NewEncoder(w).Encode(map[string][]GWSandbox{"sandboxes": {}})
		default:
			http.NotFound(w, r)
		}
	})
	go func() {
		_ = runner.Run(ctx, []string{public.URL}, func(_ context.Context, l net.Listener) { _ = http.Serve(l, api) }, nil)
	}()
	for !g.control.Connected(g.id) {
		if ctx.Err() != nil {
			t.Fatal("control link timeout")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := g.WaitTransportReady(ctx); err != nil {
		t.Fatal(err)
	}
	if g.CheckCreate(ctx, "default") != nil || g.CheckCreate(ctx, "offline") == nil {
		t.Fatal("unexpected create routing")
	}
	if list, err := g.List(ctx); err == nil || list != nil {
		t.Fatal("incomplete global inventory")
	}
	m := NewManager(g, ManagerOptions{InstallationID: testInstallationID})
	inventory := m.ManagedInventory(ctx)
	if inventory.Err() == nil || !inventory.Observed(qualifiedGatewayID(g.id, "ok")) || inventory.Observed(qualifiedGatewayID("offline", "down")) || inventory.Observed("reserve-unknown") || inventory.Observed(qualifiedGatewayID("removed", "old")) {
		t.Fatalf("unsafe partial observation %+v", inventory)
	}
}

func inventoryTestHandler(g *GatewayClient, current *atomic.Pointer[link.Agent], malformed *atomic.Bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a := current.Load()
		if r.URL.Path == "/api/v1/capabilities" {
			_ = json.NewEncoder(w).Encode(GatewayInfo{Driver: "docker"})
			return
		}
		if r.URL.Path == inventoryPath && malformed.Load() {
			_, _ = w.Write([]byte("{}"))
			return
		}
		if r.URL.Path == inventoryPath && a != nil {
			_ = json.NewEncoder(w).Encode(map[string][]GWSandbox{"sandboxes": {{RuntimeBinding: a.Binding(), ID: a.Instance, Labels: map[string]string{gatewayBindingLabel: g.id}, Status: sandboxstate.SandboxGatewayRunning}}})
			return
		}
		if r.URL.Path == inventoryPath && a == nil {
			_ = json.NewEncoder(w).Encode(map[string][]GWSandbox{"sandboxes": {}})
			return
		}
		if a != nil && r.URL.Path == "/api/v1/sandboxes/"+a.Instance {
			_ = json.NewEncoder(w).Encode(GWSandbox{RuntimeBinding: a.Binding(), ID: a.Instance, Labels: map[string]string{gatewayBindingLabel: g.id}, Status: sandboxstate.SandboxGatewayRunning})
			return
		}
		http.NotFound(w, r)
	})

}

func checkInventoryRetirement(t *testing.T, ctx context.Context, g *GatewayClient, current *atomic.Pointer[link.Agent], malformed *atomic.Bool, id string, count func() int) {
	t.Helper()
	if _, err := g.List(ctx); err != nil || count() != 5 {
		t.Fatal("disconnect lost adapters", err)
	}
	current.Store(nil)
	if _, err := g.List(ctx, "label:other"); err != nil || count() != 5 {
		t.Fatal("filtered list lost adapters", err)
	}
	malformed.Store(true)
	if _, err := g.List(ctx); err == nil || count() != 5 {
		t.Fatal("missing list lost adapters", err)
	}
	malformed.Store(false)
	if _, err := g.Get(ctx, id); err == nil {
		t.Fatal("runner still has guest")
	}
	inventory, err := g.List(ctx)
	if err != nil || len(inventory) != 0 {
		t.Fatal("inventory", err)
	}
	if count() != 0 {
		t.Fatalf("guest %s left %d listeners", id, count())
	}
}

func TestCloseReservationWaitsForAllPoolsConcurrently(t *testing.T) {
	for _, allowed := range []bool{true, false} {
		t.Run(fmt.Sprintf("peer-closed-%t", allowed), func(t *testing.T) {
			var calls atomic.Int32
			both := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = r.Body.Close()
				if calls.Add(1) == 2 {
					close(both)
				}
				select {
				case <-r.Context().Done():
					return
				case <-both:
					_ = json.NewEncoder(w).Encode(map[string]bool{"closed": allowed || r.Header.Get("Authorization") != "Bearer peer"})
				}
			}))
			defer server.Close()
			g := fixtureRunnerClient(server.URL, "local")
			g.runners["peer"] = NewRunnerClient("peer", "peer", server.URL, http.DefaultTransport, &fixtureServices{})
			defer func() { _ = g.Close() }()
			m := &Manager{gw: g, installationID: "test"}
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			if got := m.CloseReservation(ctx, "busy"); got != allowed || calls.Load() != 2 {
				t.Fatalf("closed=%v requests=%d", got, calls.Load())
			}
		})
	}
}
