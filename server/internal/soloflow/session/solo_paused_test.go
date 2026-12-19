package session

import (
	"context"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandboxgw/sandboxtest"
)

type pausedTurnFixture struct {
	gateway   *sandboxtest.FakeGateway
	svc       *SandboxService
	solo      *SoloService
	row       models.Sandbox
	sessionID string
}

func newPausedTurnFixture(t *testing.T, status models.SoloStatus) pausedTurnFixture {
	t.Helper()
	solo, svc, gateway, db := newSoloFixture(t, 0, 2)
	view, err := solo.Create(t.Context(), "alice", SoloCreateInput{ProjectID: testProject(t, solo, nil), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "running", func() bool { r, err := solo.Load(view.ID); return err == nil && r.Status == status })
	c, err := solo.Load(view.ID)
	if err != nil {
		t.Fatal(err)
	}
	var box models.Sandbox
	if err := db.First(&box, c.SandboxID).Error; err != nil {
		t.Fatal(err)
	}
	return pausedTurnFixture{gateway: gateway, svc: svc, solo: solo, row: box, sessionID: view.ID}
}

func TestSoloTurnRetriesFailedWake(t *testing.T) {
	prev := soloWakeRetryDelay
	soloWakeRetryDelay = time.Millisecond
	t.Cleanup(func() { soloWakeRetryDelay = prev })

	t.Run("a transient wake failure does not fail the turn", func(t *testing.T) {
		f := newPausedTurnFixture(t, models.SoloStatusRunning)
		f.gateway.SetStatus(f.row.Name, "stopped")
		f.gateway.FailStartTimes = 1
		id, _, err := f.solo.runtime.Acquire(f.sessionID).waitSandbox(context.Background())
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
		f := newPausedTurnFixture(t, models.SoloStatusRunning)
		f.gateway.SetStatus(f.row.Name, "stopped")
		f.gateway.FailStart = true
		if _, _, err := f.solo.runtime.Acquire(f.sessionID).waitSandbox(context.Background()); err == nil {
			t.Fatal("turn waited forever on a sandbox that cannot resume")
		}
		if !f.gateway.Has(f.row.Name) {
			t.Fatal("failed wake destroyed the sandbox")
		}
	})
}
