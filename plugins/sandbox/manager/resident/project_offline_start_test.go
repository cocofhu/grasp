package resident

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	"github.com/cocofhu/grasp/plugins/sandbox/settings"
)

func TestInterruptedCreateProbesOfflineRuntime(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	key := rand.Text() + rand.Text()
	g, err := gateway.NewConfiguredGatewayClient(settings.SandboxConfig{
		Runners:       []settings.RunnerConfig{{ID: "offline", APIKey: rand.Text() + rand.Text()}, {ID: "p", APIKey: key}},
		DefaultRunner: "offline",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = g.Close() }()
	svc := newSandboxService(t, newTestDB(t), &dockerState{})
	svc.mgr = gateway.NewManager(g, gateway.ManagerOptions{InstallationID: "test"})
	svc.SetMaxSandboxes(3)
	row := sandboxrecord.Resident{
		Name: "reserve-original", ProjectOwner: "alice", ProjectID: "shop",
		Status: sandboxstate.SandboxStatusCreating, StartState: sandboxstate.SandboxStartChecking,
	}
	if err := svc.createSandboxRow(&row); err != nil {
		t.Fatal(err)
	}
	unconfirmed := sandboxrecord.Resident{
		Name: "reserve-unknown", ProjectOwner: "alice", ProjectID: "other",
		Status: sandboxstate.SandboxStatusCreating, StartState: sandboxstate.SandboxStartChecking,
	}
	if err := svc.createSandboxRow(&unconfirmed); err != nil {
		t.Fatal(err)
	}
	// The provider briefly ran, then stopped before its Runtime connected.
	// List returns the last recorded state until someone calls /status.
	var stopped atomic.Bool
	guest := gateway.GWSandbox{
		ID: "original", RuntimeBinding: "binding", Status: sandboxstate.SandboxGatewayRunning,
		Labels: map[string]string{
			"grasp.gateway.id": "p", "grasp.managed": "test", gateway.CorrelationNameKey(): row.Name,
		},
	}
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var response any
		switch r.URL.Path {
		case "/api/v1/capabilities":
			response = gateway.GatewayInfo{Driver: "docker"}
		case "/api/v1/sandboxes":
			response = map[string]any{"sandboxes": []gateway.GWSandbox{guest}}
		case "/api/v1/sandboxes/original/status":
			status := sandboxstate.SandboxObservationRunning
			if stopped.Load() {
				status = sandboxstate.SandboxObservationStopped
			}
			response = map[string]string{"status": string(status)}
		case "/api/v1/sandboxes/original":
			response = guest
		default:
			http.NotFound(w, r)
			return
		}
		if err := json.NewEncoder(w).Encode(response); err != nil {
			t.Errorf("encode %s: %v", r.URL.Path, err)
		}
	})
	public := httptest.NewServer(g.WithMachineLinks(http.NotFoundHandler()))
	defer public.Close()
	runner := link.Agent{Pool: "p", Key: key}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = runner.Run(ctx, []string{public.URL}, func(_ context.Context, l net.Listener) { _ = http.Serve(l, api) }, nil)
	}()
	defer func() { cancel(); <-done }()
	if err := g.WaitTransportReady(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ProjectSandbox(ctx, "alice", "new", nil); err == nil {
		t.Fatal("unexpected fallback from offline default")
	}
	svc.ReconcileOnStartup(ctx)
	pending, err := svc.Get(row.ID)
	if err != nil || pending.StartState != sandboxstate.SandboxStartChecking {
		t.Fatalf("temporary disconnect released reservation: %+v %v", pending, err)
	}
	stopped.Store(true)
	svc.RecoverProjectSandboxes(ctx)
	got, err := svc.Get(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	capacity, err := svc.Capacity()
	if err != nil {
		t.Fatal(err)
	}
	unknown, err := svc.Get(unconfirmed.ID)
	if err != nil || unknown.StartState != sandboxstate.SandboxStartChecking || unknown.Name != unconfirmed.Name {
		t.Fatalf("partial inventory lost reservation: %+v %v", unknown, err)
	}
	if capacity.Used != 1 || got.Status != sandboxstate.SandboxStatusStopped || got.StartState != sandboxstate.SandboxStartNormal || got.Name == row.Name {
		t.Fatalf("stopped instance not adopted: status=%s start=%s name=%s used=%d", got.Status, got.StartState, got.Name, capacity.Used)
	}
}
