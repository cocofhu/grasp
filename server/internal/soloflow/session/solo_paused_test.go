package session

import (
	"context"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandboxgw/sandboxtest"
)

type pausedTurnFixture struct {
	gateway *sandboxtest.FakeGateway
	svc     *SandboxService
	solo    *SoloService
	row     models.Sandbox
}

func newPausedTurnFixture(t *testing.T, status models.SoloStatus) pausedTurnFixture {
	t.Helper()
	solo, svc, gateway, db := newSoloFixture(t, 0, 2)
	box := models.Sandbox{Name: "paused-resident", Purpose: models.SandboxPurposeSolo, Profile: "agentA", Status: "running", ThreadID: "session", Token: "token"}
	if err := db.Create(&box).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.SoloSession{ID: "session", AgentName: "agentA", UserID: "alice", Status: status, SandboxID: box.ID}).Error; err != nil {
		t.Fatal(err)
	}
	return pausedTurnFixture{gateway: gateway, svc: svc, solo: solo, row: box}
}

func TestSoloTurnRetriesFailedWake(t *testing.T) {
	prev := soloWakeRetryDelay
	soloWakeRetryDelay = time.Millisecond
	t.Cleanup(func() { soloWakeRetryDelay = prev })

	t.Run("a transient wake failure does not fail the turn", func(t *testing.T) {
		f := newPausedTurnFixture(t, models.SoloStatusRunning)
		f.gateway.SetStatus(f.row.Name, "stopped")
		f.gateway.FailStartTimes = 1
		id, _, err := f.solo.runtime.Acquire("session", false).waitSandbox(context.Background())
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
		if _, _, err := f.solo.runtime.Acquire("session", false).waitSandbox(context.Background()); err == nil {
			t.Fatal("turn waited forever on a sandbox that cannot resume")
		}
		if !f.gateway.Has(f.row.Name) {
			t.Fatal("failed wake destroyed the sandbox")
		}
	})
}
