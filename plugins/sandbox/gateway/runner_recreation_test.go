package gateway

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

// A sibling server did the stop. This server observes each new Runtime through the Runner.
func TestRemoteRecreationRetiresOldRuntimeListeners(t *testing.T) {
	g := poolClient(t)
	public := httptest.NewServer(g.WithMachineLinks(http.NotFoundHandler()))
	t.Cleanup(public.Close)
	origins := []string{public.URL}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	runner := link.Agent{Pool: g.id, Key: g.apiKey}
	var current atomic.Pointer[link.Agent]
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/capabilities":
			_ = json.NewEncoder(w).Encode(GatewayInfo{Driver: "docker"})
		case "/api/v1/sandboxes/guest":
			a := current.Load()
			_ = json.NewEncoder(w).Encode(GWSandbox{RuntimeBinding: a.Binding(), ID: a.Instance, Labels: map[string]string{gatewayBindingLabel: g.id}, Status: sandboxstate.SandboxGatewayRunning})
		default:
			http.NotFound(w, r)
		}
	})
	go func() {
		_ = runner.Run(ctx, origins, func(_ context.Context, l net.Listener) { _ = http.Serve(l, api) }, nil)
	}()
	if err := g.WaitTransportReady(ctx); err != nil {
		t.Fatal(err)
	}
	wait := func(condition func() bool) {
		for !condition() {
			select {
			case <-ctx.Done():
				t.Fatal("link did not settle")
			case <-time.After(5 * time.Millisecond):
			}
		}
	}
	var baseline int
	for i := range 3 {
		a := &link.Agent{Pool: g.id, Instance: "guest", Key: link.Issue(g.apiKey, g.id, "guest")}
		current.Store(a)
		cycle, stop := context.WithCancel(ctx)
		t.Cleanup(stop)
		go func() { _ = a.Run(cycle, origins, serveTestGuest, nil) }()
		wait(func() bool { return g.guests.Connected(a.Binding()) })
		record, err := g.Get(ctx, qualifiedGatewayID(g.id, a.Instance))
		if err != nil {
			t.Fatal(err)
		}
		assertNamedService(t, record.Endpoint("ssh"), link.Target{Service: link.SSH})
		address, err := g.Application(ctx, record, 8080)
		if err != nil {
			t.Fatal(err)
		}
		assertNamedService(t, address, link.Target{Service: link.Application, Port: 8080})
		g.bridge.mu.Lock()
		n := len(g.bridge.listeners)
		g.bridge.mu.Unlock()
		t.Logf("incarnation %d, active guest endpoints=%d, total loopback listeners=%d", i+1, len(record.Endpoints), n)
		if i == 0 {
			baseline = n
		} else if n != baseline {
			t.Error("listeners leaked across remote recreation")
		}
		stop()
		wait(func() bool { return !g.guests.Connected(a.Binding()) })
	}
}
