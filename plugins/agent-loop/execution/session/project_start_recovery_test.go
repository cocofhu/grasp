package session

import (
	"context"
	"testing"
	"time"

	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func seedWaitingChats(t *testing.T, s *Service, sandboxID uint) func(string, sessionstate.Status) {
	t.Helper()
	for _, id := range []string{"a", "b", "closed"} {
		row := conversationapi.Session{ID: id, ChatID: id, UserID: "alice", AgentName: "agentA", ProjectID: "shop", SandboxID: sandboxID, Status: sessionstate.Starting}
		if id == "closed" {
			row.Status = sessionstate.Closed
		}
		if err := s.CreateSession(&row); err != nil {
			t.Fatal(err)
		}
	}
	return func(id string, want sessionstate.Status) {
		t.Helper()
		got, err := s.Require(id, "alice")
		if err != nil || got.Status != want || got.SandboxID != sandboxID || (want == sessionstate.Error && got.Error == "") {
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
			reservation := sandboxschema.Sandbox{ProjectID: "shop", ProjectOwner: "alice", Name: "reservation", Status: sandboxstate.SandboxStatusPulling}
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
				check("a", sessionstate.Starting)
				testGateway.FailStatus = false
				testGateway.FailGet = true
				svc.RecoverProjectSandboxes(t.Context())
				check("b", sessionstate.Starting)
				testGateway.FailGet = false
				svc.RecoverProjectSandboxes(t.Context())
			}
			check("closed", sessionstate.Closed)
			if tc.missing {
				check("a", sessionstate.Error)
				check("b", sessionstate.Error)
				return
			}
			check("a", sessionstate.Running)
			check("b", sessionstate.Running)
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
	reservation := sandboxschema.Sandbox{ProjectID: "project", ProjectOwner: "alice", Name: "allocated", Status: sandboxstate.SandboxStatusRunning}
	if err := db.Create(&reservation).Error; err != nil {
		t.Fatal(err)
	}
	row := conversationschema.Conversation{ID: "first", UserID: "alice", AgentName: "agentA", SandboxID: reservation.ID, Status: sessionstate.Starting}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	s.ReconcileSandboxReferences()
	if current, err := s.Require(row.ID, row.UserID); err != nil || current.Status != sessionstate.Running {
		t.Fatalf("did not apply pre-crash resident result: %+v, %v", current, err)
	}
}
