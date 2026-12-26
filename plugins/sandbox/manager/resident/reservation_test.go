package resident

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

func TestEmptyInventoryCannotReleaseRacingCreate(t *testing.T) {
	state := &dockerState{}
	svc := newSandboxService(t, newTestDB(t), state)
	row := sandboxrecord.Resident{Name: "pending", ProjectOwner: "alice", ProjectID: "shop", Status: sandboxstate.SandboxStatusCreating, StartState: sandboxstate.SandboxStartChecking}
	if err := svc.createSandboxRow(&row); err != nil {
		t.Fatal(err)
	}
	// The response was lost. The inventory snapshot precedes the commit.
	var first atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/sandboxes" && first.CompareAndSwap(false, true) {
			state.fg.Seed("accepted")
			state.fg.SetLabel("accepted", gateway.CorrelationNameKey(), row.Name)
			_, _ = w.Write([]byte(`{"sandboxes":[]}`))
			return
		}
		state.fg.Server.Config.Handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	svc.mgr = gateway.NewManager(sandboxtest.Client(server.URL, ""), gateway.ManagerOptions{InstallationID: sandboxtest.InstallationID})
	for range 2 {
		svc.RecoverProjectSandboxes(t.Context())
		if c, err := svc.Capacity(); err != nil || c.Used != 1 {
			t.Fatalf("lost quota for accepted guest: %+v %v", c, err)
		}
	}
	if got, err := svc.Get(row.ID); err != nil || got.Name != sandboxtest.LocalID("accepted") || got.StartState != sandboxstate.SandboxStartNormal {
		t.Fatalf("missed accepted guest: %+v %v", got, err)
	}
}

func TestUnconfirmedCloseKeepsQuota(t *testing.T) {
	state := &dockerState{}
	svc := newSandboxService(t, newTestDB(t), state)
	row := sandboxrecord.Resident{Name: "unsettled", ProjectOwner: "alice", ProjectID: "new", Status: sandboxstate.SandboxStatusCreating, StartState: sandboxstate.SandboxStartChecking}
	if err := svc.createSandboxRow(&row); err != nil {
		t.Fatal(err)
	}
	var probes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/reservations/close" {
			switch probes.Add(1) {
			case 1:
				http.NotFound(w, r)
				return
			case 2:
				_, _ = w.Write([]byte("{}"))
				return
			}
		}
		state.fg.Server.Config.Handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	svc.mgr = gateway.NewManager(sandboxtest.Client(server.URL, ""), gateway.ManagerOptions{InstallationID: sandboxtest.InstallationID})
	for _, want := range []int{1, 1, 0} {
		svc.RecoverProjectSandboxes(t.Context())
		if c, err := svc.Capacity(); err != nil || int(c.Used) != want {
			t.Fatalf("want %d reserved, got %+v: %v", want, c, err)
		}
	}
}
