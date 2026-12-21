package session

import (
	"sync"
	"testing"

	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
	conversationopsapi "github.com/cocofhu/grasp/internal/conversationops/api"
)

func TestTurnStatesAcrossControllers(t *testing.T) {
	a, row := readySource(t)
	agent := newRestoreChat(true)
	a.SetChatterForTest(agent)
	// Both controllers are running before the queue exists.
	b := New(a.db, a.sbx, a.agents, a.repositories)
	b.SetProjects(a.projects, a.env)
	b.RestoreQueuedTurns()
	send := func(text string) string {
		t.Helper()
		receipt, err := a.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{ClientMessageID: text, Text: text})
		if err != nil {
			t.Fatal(err)
		}
		return receipt.UserMsgID
	}
	first := send("first")
	release := sync.OnceFunc(func() {
		close(agent.release)
		waitFor(t, "queue drained", a.findQueue(row.ID).Idle)
	})
	defer release()
	waitFor(t, "first turn dispatched", func() bool { return len(agent.seen()) == 1 })
	second, removed := send("second"), send("withdrawn")
	if err := a.RemoveQueued(row.ID, row.UserID, removed); err != nil {
		t.Fatal(err)
	}
	check := func(wantFirst, wantSecond conversationapi.TurnState) {
		t.Helper()
		for _, svc := range []*Service{a, b} {
			states, err := svc.TurnStates(t.Context(), row.ID, row.UserID, []string{first, second, removed})
			if err != nil || states[first] != wantFirst || states[second] != wantSecond || states[removed] != conversationapi.TurnAbsent {
				t.Fatalf("first=%s second=%s removed=%s err=%v", states[first], states[second], states[removed], err)
			}
		}
	}
	receipt, err := b.MessageReceipt(t.Context(), row.ID, row.UserID, "second")
	if err != nil || receipt.State != conversationopsapi.ReceiptAccepted || receipt.UserMsgID != second {
		t.Fatalf("peer receipt = %+v, err = %v", receipt, err)
	}
	check(conversationapi.TurnActive, conversationapi.TurnQueued)
	release()
	check(conversationapi.TurnSucceeded, conversationapi.TurnSucceeded)
	if len(agent.seen()) != 2 {
		t.Fatal("unexpected number of prompts")
	}
}
