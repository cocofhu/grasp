package session

import (
	"testing"

	"github.com/google/uuid"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/agent-loop/chatcmd"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
)

func TestRolloutNewPrivateSession(t *testing.T) {
	for _, source := range []string{"46", "55"} {
		t.Run(source, func(t *testing.T) {
			t.Setenv("GRASP_ROLLOUT_SOURCE_TABLES", source)
			s, row := readySource(t)
			s.SetChatterForTest(titledChat{titles: []string{"New title"}})
			if _, err := s.SendWithReferences(row.ID, row.UserID, "First message.", nil, nil); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "private message settled", s.findQueue(row.ID).Idle)
			updated, err := s.Require(row.ID, row.UserID)
			if err != nil || updated.Title != row.Title {
				t.Fatal("enabled automatic naming during rollout", updated, err)
			}
		})
	}
}

func TestRolloutExistingAutomaticTitle(t *testing.T) {
	owner, row := readySource(t)
	t.Setenv("GRASP_ROLLOUT_SOURCE_TABLES", "55")
	peer, _ := newSiblingController(t, owner)
	peer.SetChatterForTest(titledChat{titles: []string{"New title"}})
	if _, err := peer.SendWithReferences(row.ID, row.UserID, "First message.", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "existing automatic title", func() bool {
		updated, err := owner.Require(row.ID, row.UserID)
		return err == nil && updated.Title == "New title"
	})
}

func TestRolloutSharedChatAdmission(t *testing.T) {
	t.Setenv("GRASP_ROLLOUT_SOURCE_TABLES", "55")
	owner, _, shared := sharedChatFixture(t)
	t.Setenv("GRASP_ROLLOUT_SOURCE_TABLES", "46")
	peer, _ := newSiblingController(t, owner)
	t.Setenv("GRASP_ROLLOUT_SOURCE_TABLES", "")
	for _, parent := range []string{"", shared.ID} {
		input := conversationopsapi.CreateInput{ProjectID: shared.ProjectID, ParentSessionID: parent, RequestID: uuid.NewString(), AgentName: "agentA"}
		if _, err := peer.Create(t.Context(), "bob", input); !apperr.IsCode(err, apperr.APIServiceUnavailable) {
			t.Fatal("shared creation", err)
		}
	}
	input := conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: "hello"}
	for _, actor := range []string{"alice", "bob"} {
		if _, err := peer.QueueTurn(shared.ID, actor, input); !apperr.IsCode(err, apperr.APIServiceUnavailable) {
			t.Fatal("accepted a new shared message", actor, err)
		}
	}
	owner.SetChatterForTest(titledChat{})
	ack, err := owner.QueueTurn(shared.ID, "bob", input)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "shared message settled", owner.findQueue(shared.ID).Idle)
	replay, err := peer.QueueTurn(shared.ID, "bob", input)
	if err != nil || ack.UserMsgID != replay.UserMsgID {
		t.Fatal("receipt replay", replay, err)
	}
	page, err := peer.MessagePage(shared.ID, "bob", "", 30)
	if err != nil || len(page.Messages) != 2 || page.Messages[0].Sender != "bob" {
		t.Fatal("stored sender", page, err)
	}
}

func TestRolloutCompactRemainsLocal(t *testing.T) {
	for _, source := range []string{"46", "55"} {
		t.Run(source, func(t *testing.T) {
			t.Setenv("GRASP_ROLLOUT_SOURCE_TABLES", source)
			s, row := readySource(t)
			s.SetChatterForTest(newRestoreChat(false))
			compactSend(t, s, row, "first")
			waitFor(t, "first message", s.findQueue(row.ID).Idle)
			id := compactSend(t, s, row, "/compact")
			waitFor(t, "context command", s.findQueue(row.ID).Idle)
			updated, err := s.Require(row.ID, row.UserID)
			if err != nil || updated.ContextResetPending != chatcmd.Compact {
				t.Fatal("missing local context reset", err)
			}
			messages, err := s.Messages(row.ID, row.UserID)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range messages {
				if m.ID == id && len(m.Events) == 0 {
					return
				}
			}
			t.Fatal("expected a legacy command marker without native compaction events")
		})
	}
}
