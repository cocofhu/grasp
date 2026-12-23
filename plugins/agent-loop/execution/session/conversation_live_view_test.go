package session

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

// A sandbox whose gateway probes hang (guest out of memory, relay timing out)
// must not keep the saved session from loading.
func TestConversationGetReturnsSavedSessionWhenLiveProbesHang(t *testing.T) {
	var probes, cancelled atomic.Int32
	testGateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		probes.Add(1)
		select {
		case <-r.Context().Done():
			cancelled.Add(1)
		case <-time.After(30 * time.Second):
		}
	}))
	defer testGateway.Close()
	conversation, _, _, db, _ := newConversationFixtureWithManager(t, 0, 3, func(*sandboxtest.FakeGateway) *gateway.Manager {
		return gateway.NewManager(sandboxtest.Client(testGateway.URL, ""), gateway.ManagerOptions{InstallationID: sandboxtest.InstallationID})
	})
	budget := conversationLiveViewBudget
	conversationLiveViewBudget = 100 * time.Millisecond
	defer func() { conversationLiveViewBudget = budget }()

	box := sandboxschema.Sandbox{Name: sandboxtest.LocalID("overloaded"), Status: "running", SupportsIDE: true}
	if err := db.Create(&box).Error; err != nil {
		t.Fatal(err)
	}
	row := conversationschema.Conversation{ID: "overloaded", UserID: "alice", AgentName: "agentA", Status: sessionstate.Running, SandboxID: box.ID}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}

	started := time.Now()
	view, err := conversation.Get(context.Background(), row.ID, "alice")
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("detail waited %s for a hanging sandbox", elapsed)
	}
	if err != nil {
		t.Fatal(err)
	}
	if view.Status != sessionstate.Running || view.Sandbox == nil {
		t.Fatalf("saved session missing: %+v", view)
	}
	if view.Sandbox.Status != "running" || view.Sandbox.ContainerStatus != "unknown" || !view.Sandbox.HasCodeServer {
		t.Fatalf("an unanswered probe must leave saved state and an unknown live status: %+v", view.Sandbox)
	}
	if probes.Load() == 0 {
		t.Fatal("live status was never probed")
	}
	waitFor(t, "abandoned probes cancelled", func() bool { return cancelled.Load() == probes.Load() })
}
