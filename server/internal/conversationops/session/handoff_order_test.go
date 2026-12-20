package session

import (
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/apperr"
	conversationopsapi "github.com/cocofhu/grasp/internal/conversationops/api"
	"github.com/cocofhu/grasp/internal/turnqueue"
)

func TestHandoffKeepsRecordedPromptFirstUntilDispatchOrWithdrawal(t *testing.T) {
	s, source := readySource(t)
	s.SetChatterForTest(newRestoreChat(false))
	id := startBlockedHandoff(t, s, source)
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
	if err := s.Cancel(id, owner); err != nil {
		t.Fatal(err)
	}
	checkHandoffOrder(t, s, id)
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
