package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

// A sibling server did the stop. This server observes each new Runtime through the Runner.
func TestRemoteRecreationRetiresOldRuntimeListeners(t *testing.T) {
	g, control := testPool(t, "pool")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	var current atomic.Pointer[link.Agent]
	var pool *testGateway
	control.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/capabilities":
			_ = json.NewEncoder(w).Encode(GatewayInfo{Driver: "docker"})
		case "/api/v1/sandboxes/guest":
			a := current.Load()
			_ = json.NewEncoder(w).Encode(GWSandbox{RunnerOnline: pool.Connected(a.Binding()), RuntimeBinding: a.Binding(), ID: a.Instance, Labels: map[string]string{gatewayBindingLabel: g.id}, Status: sandboxstate.SandboxGatewayRunning})
		default:
			http.NotFound(w, r)
		}
	})
	pool = startTestGateway(t, control, g.apiKey, current.Load)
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
		a := &link.Agent{RootCA: pool.ca, Generation: "current", Pool: g.id, Instance: "guest", Key: link.Issue(g.apiKey, g.id, "guest")}
		current.Store(a)
		cycle, stop := context.WithCancel(ctx)
		t.Cleanup(stop)
		go func() { _ = a.Run(cycle, pool.endpoint, serveTestGuest, nil) }()
		wait(func() bool { return pool.Connected(a.Binding()) })
		record, err := g.Get(ctx, qualifiedGatewayID(g.id, a.Instance))
		if err != nil {
			t.Fatal(err)
		}
		assertServiceReply(t, openTestSSH(t, g, record), link.Target{Service: link.SSH})
		dial, err := (&Manager{gw: g}).ApplicationDialer(ctx, record.ID, 8080)
		if err != nil {
			t.Fatal(err)
		}
		app, err := dial(ctx)
		if err != nil {
			t.Fatal(err)
		}
		assertServiceReply(t, app, link.Target{Service: link.Application, Port: 8080})
		g.bridge.mu.Lock()
		n := len(g.bridge.listeners)
		g.bridge.mu.Unlock()
		t.Logf("incarnation %d, active guest endpoints=%d, total loopback listeners=%d", i+1, len(record.Endpoints), n)
		if n != 1 || len(record.Endpoints) != 1 || record.Endpoint("session") == "" || record.Endpoint("cdp") != "" {
			t.Errorf("want only session, got %d listeners and %d endpoints", n, len(record.Endpoints))
		}
		if i == 0 {
			baseline = n
		} else if n != baseline {
			t.Error("listeners leaked across remote recreation")
		}
		stop()
		wait(func() bool { return !pool.Connected(a.Binding()) })
	}
}
