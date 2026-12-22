package session

import (
	"context"
	"testing"
	"time"

	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/internal/models"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func seedWaitingChats(t *testing.T, s *Service, sandboxID uint) func(string, models.ConversationStatus) {
	t.Helper()
	for _, id := range []string{"a", "b", "closed"} {
		row := conversationapi.Session{ID: id, ChatID: id, UserID: "alice", AgentName: "agentA", ProjectID: "shop", SandboxID: sandboxID, Status: models.ConversationStatusStarting}
		if id == "closed" {
			row.Status = models.ConversationStatusClosed
		}
		if err := s.CreateSession(&row); err != nil {
			t.Fatal(err)
		}
	}
	return func(id string, want models.ConversationStatus) {
		t.Helper()
		got, err := s.Require(id, "alice")
		if err != nil || got.Status != want || got.SandboxID != sandboxID || (want == models.ConversationStatusError && got.Error == "") {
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
			s, svc, testGateway, db := newConversationFixture(t, 0, 1)
			reservation := sandboxschema.Sandbox{ProjectID: "shop", ProjectOwner: "alice", Name: "reservation", Status: models.SandboxStatusPulling}
			if err := db.Create(&reservation).Error; err != nil {
				t.Fatal(err)
			}
			check := seedWaitingChats(t, s, reservation.ID)
			if !tc.missing {
				testGateway.Seed("allocated")
				testGateway.SetLabel("allocated", gateway.CorrelationNameKey(), reservation.Name)
			}
			testGateway.FailStatus = tc.transient
			svc.ReconcileOnStartup(t.Context())
			if tc.transient {
				check("a", models.ConversationStatusStarting)
				testGateway.FailStatus = false
				testGateway.FailGet = true
				svc.RecoverProjectSandboxes(t.Context())
				check("b", models.ConversationStatusStarting)
				testGateway.FailGet = false
				svc.RecoverProjectSandboxes(t.Context())
			}
			check("closed", models.ConversationStatusClosed)
			if tc.missing {
				check("a", models.ConversationStatusError)
				check("b", models.ConversationStatusError)
				return
			}
			check("a", models.ConversationStatusRunning)
			check("b", models.ConversationStatusRunning)
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			id, _, err := (&conversationChat{svc: s, id: "b"}).waitSandbox(ctx)
			if err != nil || id != reservation.ID {
				t.Fatalf("first queued turn could not run: id=%d err=%v", id, err)
			}
		})
	}
}

func TestRestartAfterResidentCommitBeforeSessionNotification(t *testing.T) {
	s, _, _, db := newConversationFixture(t, 0, 1)
	reservation := sandboxschema.Sandbox{ProjectID: "project", ProjectOwner: "alice", Name: "allocated", Status: models.SandboxStatusRunning}
	if err := db.Create(&reservation).Error; err != nil {
		t.Fatal(err)
	}
	row := conversationschema.Conversation{ID: "first", UserID: "alice", AgentName: "agentA", SandboxID: reservation.ID, Status: models.ConversationStatusStarting}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	s.ReconcileSandboxReferences()
	if current, err := s.Require(row.ID, row.UserID); err != nil || current.Status != models.ConversationStatusRunning {
		t.Fatalf("did not apply pre-crash resident result: %+v, %v", current, err)
	}
}
