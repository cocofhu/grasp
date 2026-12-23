package resident

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

// Delay exactly one live request. A sibling can wake the same guest, but
// neither controller may reclaim it during an active WebSocket handshake.
func TestReadinessProbeDoesNotBlockSibling(t *testing.T) {
	for _, stage := range []string{"gateway", "websocket", "cancel"} {
		t.Run(stage, func(t *testing.T) { checkConcurrentReadiness(t, stage) })
	}
}

func checkConcurrentReadiness(t *testing.T, stage string) {
	t.Helper()
	guest, _ := sandboxtest.ACPServer(t)
	defer guest.Close()
	var hold atomic.Bool
	entered, resume := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(resume) })
	pause := func(r *http.Request) {
		if hold.CompareAndSwap(true, false) {
			close(entered)
			select {
			case <-resume:
			case <-r.Context().Done():
			}
		}
	}
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if stage != "gateway" && r.URL.Query().Get("probe") == "ready" {
			pause(r)
		}
		guest.Config.Handler.ServeHTTP(w, r)
	}))
	defer bridge.Close()
	db := newTestDB(t)
	ds := &dockerState{acpPort: bridge.Listener.Addr().(*net.TCPAddr).Port}
	svc := newSandboxService(t, db, ds)
	svc.conversationBridgeReady = nil
	control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if stage == "gateway" && strings.HasSuffix(r.URL.Path, "/status") {
			pause(r)
		}
		ds.fg.Server.Config.Handler.ServeHTTP(w, r)
	}))
	defer control.Close()
	defer release()
	svc.mgr = gateway.NewManager(sandboxtest.Client(control.URL, ""), gateway.ManagerOptions{InstallationID: sandboxtest.InstallationID})
	peer := newSandboxService(t, db, &dockerState{})
	peer.mgr = svc.mgr
	id := assertConcurrentProjectStart(t, svc, "project", nil)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if err := svc.WaitReady(ctx, id, nil); err != nil {
		t.Fatal(err)
	}

	hold.Store(true)
	first := make(chan error, 1)
	go func() { first <- svc.Wake(ctx, id) }()
	select {
	case <-entered:
	case err := <-first:
		t.Fatalf("missing readiness probe: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	second, stop := context.WithTimeout(ctx, 4*time.Second)
	defer stop()
	if err := svc.Wake(second, id); err != nil {
		t.Fatalf("sibling blocked behind readiness probe: %v", err)
	}
	if stage != "gateway" {
		assertProbePinned(t, second, id, svc, peer)
	}
	if stage == "cancel" {
		cancel()
	} else {
		release()
	}
	if err := <-first; (err != nil) != (stage == "cancel") {
		t.Fatalf("unexpected first probe result: %v", err)
	}
	row, err := svc.Get(id)
	if err != nil || row.Status != sandboxstate.SandboxStatusRunning || row.Error != "" || len(row.WorkspaceLeases.Users) != 0 {
		t.Fatalf("readiness changed the guest or leaked a lease: %v", err)
	}
}

func assertProbePinned(t *testing.T, ctx context.Context, id uint, controllers ...*Service) {
	t.Helper()
	for _, controller := range controllers {
		if err := controller.Reclaim(ctx, id); !errors.Is(err, sandboxapi.ErrWorkspaceBusy) {
			t.Fatalf("expected a shared lease during readiness, got %v", err)
		}
	}
}

// The DB still reports running when the provider auto-pauses a guest.
// All callers must be able to use the single restored allocation.
func TestConcurrentProjectWakeAfterProviderPause(t *testing.T) {
	f := newStopFixture(t)
	row := f.recovery(t)
	f.fg.Driver = "e2b"
	f.fg.SetStatus(row.Name, "stopped")
	var starts atomic.Int32
	f.fg.OnStart = func(gateway.GWStartOptions) { starts.Add(1) }
	var group sync.WaitGroup
	for range 6 {
		group.Go(func() {
			if err := f.sbx.Wake(t.Context(), row.ID); err != nil {
				t.Errorf("wake failed: %v", err)
			}
		})
	}
	group.Wait()
	if starts.Load() != 1 {
		t.Fatalf("resumed the same guest %d times", starts.Load())
	}
}
