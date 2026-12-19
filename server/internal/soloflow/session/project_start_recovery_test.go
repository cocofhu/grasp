package session

import (
	"context"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

func seedWaitingChats(t *testing.T, s *SoloService, sandboxID uint) func(string, models.SoloStatus) {
	t.Helper()
	for _, id := range []string{"a", "b", "closed"} {
		row := models.SoloSession{ID: id, ChatID: id, UserID: "alice", AgentName: "agentA", ProjectID: "shop", SandboxID: sandboxID, Status: models.SoloStatusStarting}
		if id == "closed" {
			row.Status = models.SoloStatusClosed
		}
		if err := s.CreateSession(&row); err != nil {
			t.Fatal(err)
		}
	}
	return func(id string, want models.SoloStatus) {
		t.Helper()
		got, err := s.Require(id, "alice")
		if err != nil || got.Status != want || got.SandboxID != sandboxID || (want == models.SoloStatusError && got.Error == "") {
			t.Fatalf("chat %s want %s, got %+v, %v", id, want, got, err)
		}
	}
}

func TestInterruptedAllocationSettlesEveryStartingChat(t *testing.T) {
	for _, tc := range []struct {
		name               string
		transient, missing bool
	}{
		{name: "adopt"},
		{name: "retry after gateway failure", transient: true},
		{name: "missing", missing: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, svc, gateway, db := newSoloFixture(t, 0, 1)
			reservation := models.Sandbox{ProjectID: new("shop"), ProjectOwner: "alice", Name: "reservation", Status: models.SandboxStatusPulling, Purpose: models.SandboxPurposeSolo}
			if err := db.Create(&reservation).Error; err != nil {
				t.Fatal(err)
			}
			check := seedWaitingChats(t, s, reservation.ID)
			if !tc.missing {
				gateway.Seed("allocated")
				gateway.SetLabel("allocated", sandbox.CorrelationNameKey(), reservation.Name)
			}
			gateway.FailStatus = tc.transient
			svc.ReconcileOnStartup(t.Context(), nil)
			if tc.transient {
				check("a", models.SoloStatusStarting)
				gateway.FailStatus = false
				gateway.FailGet = true
				svc.RecoverSoloSandboxes(t.Context())
				check("b", models.SoloStatusStarting)
				gateway.FailGet = false
				svc.RecoverSoloSandboxes(t.Context())
			}
			check("closed", models.SoloStatusClosed)
			if tc.missing {
				check("a", models.SoloStatusError)
				check("b", models.SoloStatusError)
				return
			}
			check("a", models.SoloStatusRunning)
			check("b", models.SoloStatusRunning)
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			id, _, err := (&soloChat{svc: s, id: "b"}).waitSandbox(ctx)
			if err != nil || id != reservation.ID {
				t.Fatalf("first queued turn could not run: id=%d err=%v", id, err)
			}
		})
	}
}

func TestRestartAfterResidentCommitBeforeSessionNotification(t *testing.T) {
	s, _, _, db := newSoloFixture(t, 0, 1)
	reservation := models.Sandbox{ProjectID: new("project"), ProjectOwner: "alice", Name: "allocated", Status: models.SandboxStatusRunning, Purpose: models.SandboxPurposeSolo}
	if err := db.Create(&reservation).Error; err != nil {
		t.Fatal(err)
	}
	row := models.SoloSession{ID: "first", UserID: "alice", AgentName: "agentA", SandboxID: reservation.ID, Status: models.SoloStatusStarting}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	s.ReconcileSandboxReferences()
	if current, err := s.Require(row.ID, row.UserID); err != nil || current.Status != models.SoloStatusRunning {
		t.Fatalf("did not apply pre-crash resident result: %+v, %v", current, err)
	}
}
