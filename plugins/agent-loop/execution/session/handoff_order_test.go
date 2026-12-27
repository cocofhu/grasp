package session

import (
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
)

func TestHandoffKeepsRecordedPromptFirstUntilDispatchOrWithdrawal(t *testing.T) {
	s, source := readySource(t)
	s.SetChatterForTest(newRestoreChat(false))
	id, _ := startBlockedHandoff(t, s, source)
	owner := source.UserID
	enqueue := func(text string) string {
		t.Helper()
		out, err := s.QueueTurn(id, owner, conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: text})
		if err != nil {
			t.Fatal(err)
		}
		return out.UserMsgID
	}
	first := s.findQueue(id).View().Pending[0].ID
	second, third := enqueue("second"), enqueue("third")
	if err := s.ReorderQueued(id, owner, []string{first, third, second}); err != nil {
		t.Fatal(err)
	}
	conflict := func(err error) {
		t.Helper()
		var app *apperr.Error
		if !errors.As(err, &app) || app.Code != apperr.RequestConflict || app.Status != http.StatusConflict {
			t.Errorf("expected conflict moving a waiter ahead of the handoff, got %v", err)
		}
	}
	conflict(s.ReorderQueued(id, owner, []string{second, third, first}))
	_, err := s.SteerQueued(t.Context(), id, owner, third)
	conflict(err)
	checkHandoffOrder(t, s, id, first, third, second)

	if err := s.RemoveQueued(id, owner, first); err != nil {
		t.Fatal(err)
	}
	if err := s.ReorderQueued(id, owner, []string{second, third}); err != nil {
		t.Fatal(err)
	}
	if out, err := s.SteerQueued(t.Context(), id, owner, third); err != nil || out != turnqueue.SteerOutcomeNext {
		t.Fatalf("ordinary steer after withdrawal: %q, %v", out, err)
	}
	checkHandoffOrder(t, s, id, third, second)
	for _, turn := range []string{third, second} {
		if err := s.RemoveQueued(id, owner, turn); err != nil {
			t.Fatal(err)
		}
	}
	checkHandoffOrder(t, s, id)
}

func TestInlineSteerRejectedBeforeHandoffStartsLeavesNoReceipt(t *testing.T) {
	s, source := readySource(t)
	agent := newRestoreChat(false)
	s.SetChatterForTest(agent)
	id, release := startBlockedHandoff(t, s, source)
	owner := source.UserID
	first := s.findQueue(id).View().Pending[0].ID
	input := conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: "follow-up", Steer: true}
	for range 2 {
		_, err := s.SubmitSteer(t.Context(), id, owner, input)
		if problem, ok := errors.AsType[*apperr.Error](err); !ok || problem.Code != apperr.RequestConflict || problem.Status != http.StatusConflict {
			t.Fatalf("expected handoff conflict, got %v", err)
		}
		receipt, err := s.MessageReceipt(t.Context(), id, owner, input.ClientMessageID)
		if err != nil || receipt.State != conversationopsapi.ReceiptAbsent {
			t.Fatalf("rejected steer left receipt %+v, err=%v", receipt, err)
		}
		checkHandoffOrder(t, s, id, first)
	}
	release()
	waitFor(t, "handoff completed", s.findQueue(id).Idle)
	assertCompletedHandoff(t, s, id, owner, "review", agent.seen())
	// A new submission with the rejected ID is now free to run.
	for range 2 {
		if out, err := s.SubmitSteer(t.Context(), id, owner, input); err != nil || out != turnqueue.SteerOutcomeNext {
			t.Fatalf("retry after handoff: %s, %v", out, err)
		}
	}
	waitFor(t, "retry completed", s.findQueue(id).Idle)
	if got := agent.seen(); len(got) != 2 || got[1] != input.Text {
		t.Fatalf("unexpected prompts: %v", got)
	}
}

func checkHandoffOrder(t *testing.T, s *Service, id string, want ...string) {
	t.Helper()
	live := s.findQueue(id).View().Pending
	stored, _, err := s.runtime.PendingStore().Load()
	if err != nil || len(live) != len(want) || len(stored[id]) != len(want) {
		t.Fatalf("want %d waiters, got %d live, %d stored, %v", len(want), len(live), len(stored[id]), err)
	}
	for i, key := range want {
		row := stored[id][i]
		if live[i].ID != key || row.ID != key || row.Started {
			t.Fatalf("turn %d: want %s, live %s stored %s started=%t", i, key, live[i].ID, row.ID, row.Started)
		}
	}
}
