package session

import (
	"context"
	"testing"
	"time"

	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

type pausedTurnFixture struct {
	gateway      *sandboxtest.FakeGateway
	svc          *SandboxService
	conversation *Service
	row          sandboxschema.Sandbox
	sessionID    string
}

func newPausedTurnFixture(t *testing.T, status sessionstate.Status) pausedTurnFixture {
	t.Helper()
	conversation, svc, gateway, db := newConversationFixture(t, 0, 2)
	view, err := conversation.Create(t.Context(), "alice", conversationopsapi.CreateInput{ProjectID: testProject(t, conversation, nil), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "running", func() bool { r, err := conversation.Load(view.ID); return err == nil && r.Status == status })
	c, err := conversation.Load(view.ID)
	if err != nil {
		t.Fatal(err)
	}
	var box sandboxschema.Sandbox
	if err := db.First(&box, c.SandboxID).Error; err != nil {
		t.Fatal(err)
	}
	return pausedTurnFixture{gateway: gateway, svc: svc, conversation: conversation, row: box, sessionID: view.ID}
}

func TestConversationTurnRetriesFailedWake(t *testing.T) {
	prev := conversationWakeRetryDelay
	conversationWakeRetryDelay = time.Millisecond
	t.Cleanup(func() { conversationWakeRetryDelay = prev })

	t.Run("a transient wake failure does not fail the turn", func(t *testing.T) {
		f := newPausedTurnFixture(t, sessionstate.Running)
		f.gateway.SetStatus(f.row.Name, "stopped")
		f.gateway.FailStartTimes = 1
		id, _, err := f.conversation.runtime.Acquire(f.sessionID).waitSandbox(context.Background())
		if err != nil {
			t.Fatalf("first message failed on a transient wake error: %v", err)
		}
		if id != f.row.ID {
			t.Fatalf("sandbox = %d, want %d", id, f.row.ID)
		}
		if st := f.svc.Manager().Status(context.Background(), f.row.Name); st != "running" {
			t.Fatalf("sandbox not resumed: %s", st)
		}
	})
	t.Run("a persistent wake failure still fails the turn", func(t *testing.T) {
		f := newPausedTurnFixture(t, sessionstate.Running)
		f.gateway.SetStatus(f.row.Name, "stopped")
		f.gateway.FailStart = true
		if _, _, err := f.conversation.runtime.Acquire(f.sessionID).waitSandbox(context.Background()); err == nil {
			t.Fatal("turn waited forever on a sandbox that cannot resume")
		}
		if !f.gateway.Has(f.row.Name) {
			t.Fatal("failed wake destroyed the sandbox")
		}
	})
}
