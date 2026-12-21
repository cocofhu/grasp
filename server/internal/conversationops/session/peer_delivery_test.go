package session

import (
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	conversationopsapi "github.com/cocofhu/grasp/internal/conversationops/api"
	"github.com/cocofhu/grasp/internal/gateway"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/turnqueue"
	turnqueueschema "github.com/cocofhu/grasp/internal/turnqueue/schema"
)

func TestPeerCancelStopsActiveAndDropsWaiters(t *testing.T) {
	chat := newGateChat(true)
	defer chat.release()
	owner, id := startSteerConversation(t, chat)
	peer, _ := newSiblingController(t, owner)
	peer.RestoreQueuedTurns()
	queueBehindRunningTurn(t, owner, id, chat)
	// A subscriber can have an empty local worker.
	peer.runtime.Acquire(id)
	if err := peer.Cancel(id, "alice"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "owner settled cancellation", owner.findQueue(id).Idle)
	rows, err := peer.Messages(id, "alice")
	if err != nil || len(rows) != 2 || rows[1].Status != models.ConversationMessageStatusStopped || chat.count() != 1 {
		t.Fatalf("cancel: messages=%v calls=%v err=%v", rows, chat.snapshot(), err)
	}
	if total, _ := pendingTurnCount(t, owner, id); total != 0 {
		t.Fatalf("pending after cancellation: %d", total)
	}
}

// Hold the cancellation after it has selected an activation. A different
// turn and its own waiter must survive delivery of the stale request.
func TestPeerCancelCannotFollowNextActivation(t *testing.T) {
	chat := newRestoreChat(true)
	finish := sync.OnceFunc(func() { close(chat.release) })
	defer finish()
	owner, id := startSteerConversation(t, chat)
	peer, _ := newSiblingController(t, owner)
	peer.RestoreQueuedTurns()
	held, release := make(chan struct{}), make(chan struct{})
	resume := sync.OnceFunc(func() { close(release) })
	defer resume()
	if err := owner.db.Callback().Create().Before("gorm:begin_transaction").Register("test:delay_cancel", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Dest.(*turnqueueschema.ChatQueueEdit); ok {
			close(held)
			<-release
		}
	}); err != nil {
		t.Fatal(err)
	}
	for _, prompt := range []string{"first", "next", "waiting"} {
		if _, err := owner.SendWithReferences(id, "alice", prompt, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, "first prompt", func() bool { return len(chat.seen()) == 1 })
	done := make(chan error, 1)
	go func() { done <- peer.Cancel(id, "alice") }()
	select {
	case <-held:
	case <-time.After(5 * time.Second):
		t.Fatal("cancel was not forwarded")
	}
	chat.release <- struct{}{}
	waitFor(t, "next prompt", func() bool { return len(chat.seen()) == 2 })
	resume()
	if err := <-done; !isEditStatus(err, http.StatusServiceUnavailable) {
		t.Fatalf("stale cancellation result: %v", err)
	}
	queue := owner.findQueue(id)
	if queue.CancelRequested() || queue.Snapshot().Waiting != 1 {
		t.Fatal("late cancellation changed the next turn or removed its waiter")
	}
	finish()
	waitFor(t, "owner drained", queue.Idle)
	if !slices.Equal(chat.seen(), []string{"first", "next", "waiting"}) {
		t.Fatalf("prompts: %v", chat.seen())
	}
}

func TestPeerSteerAfterLateAdmission(t *testing.T) {
	t.Run("already executed", func(t *testing.T) { checkPeerSteerAfterAdmission(t, "inline", false) })
	t.Run("withdrawn", func(t *testing.T) { checkPeerSteerAfterAdmission(t, "inline", true) })
	t.Run("withdrawn without client ID", func(t *testing.T) { checkPeerSteerAfterAdmission(t, "", true) })
}

func checkPeerSteerAfterAdmission(t *testing.T, clientID string, withdraw bool) {
	t.Helper()
	chat := &steerChat{gateChat: newGateChat(true), status: gateway.SteerDelivered}
	defer chat.release()
	owner, id := startSteerConversation(t, chat)
	peer, _ := newSiblingController(t, owner)
	peer.RestoreQueuedTurns()
	held, release := make(chan struct{}), make(chan struct{})
	var first atomic.Bool
	resume := sync.OnceFunc(func() { close(release) })
	defer resume()
	if err := owner.db.Callback().Query().After("gorm:query").Register("test:delay_admission_ack", func(tx *gorm.DB) {
		row, ok := tx.Statement.Dest.(*turnqueueschema.ChatQueueEdit)
		if ok && row.Done && row.Applied && first.CompareAndSwap(false, true) {
			close(held)
			<-release
		}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.SendWithReferences(id, "alice", "one", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first prompt", chat.started)
	input := conversationopsapi.TurnInput{ClientMessageID: clientID, Text: "two"}
	type response struct {
		out turnqueue.SteerOutcome
		err error
	}
	done := make(chan response, 1)
	go func() {
		out, err := peer.SubmitSteer(t.Context(), id, "alice", input)
		done <- response{out, err}
	}()
	select {
	case <-held:
	case <-time.After(5 * time.Second):
		t.Fatal("missing admission acknowledgment")
	}
	queue := owner.findQueue(id)
	if withdraw {
		item := queue.View().Pending[0]
		if item.ClientMessageID != clientID {
			t.Fatalf("queue exposed client ID %q, want %q", item.ClientMessageID, clientID)
		}
		if err := owner.RemoveQueued(id, "alice", item.ID); err != nil {
			t.Fatal(err)
		}
	}
	chat.release()
	waitFor(t, "worker drained", queue.Idle)
	resume()
	got := <-done
	if withdraw {
		if got.out != turnqueue.SteerOutcomeUnset || !isEditStatus(got.err, http.StatusNotFound) || chat.count() != 1 {
			t.Fatalf("withdrawn steer: %+v, calls=%v", got, chat.snapshot())
		}
		return
	}
	retry, err := peer.SubmitSteer(t.Context(), id, "alice", input)
	if got.err != nil || got.out != turnqueue.SteerOutcomeNext || retry != got.out || err != nil ||
		!slices.Equal(chat.snapshot(), []string{"one", "two"}) || len(chat.steered()) != 0 {
		t.Fatalf("steer: %+v retry=%q err=%v calls=%v", got, retry, err, chat.snapshot())
	}
}

// Identical inputs without a client key are independent submissions. Each
// delivery has a durable outcome, even when it joins the running turn.
func TestInlineSteerWithoutClientIDKeepsSubmissionsSeparate(t *testing.T) {
	chat := &heldSteerChat{gateChat: newGateChat(true), offered: make(chan string, 2), reply: make(chan gateway.SteerStatus, 2)}
	chat.reply <- gateway.SteerDelivered
	chat.reply <- gateway.SteerDelivered
	defer chat.release()
	s, id := startSteerConversation(t, chat)
	if _, err := s.SendWithReferences(id, "alice", "one", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first prompt", chat.started)
	for range 2 {
		result, err := s.SubmitSteer(t.Context(), id, "alice", conversationopsapi.TurnInput{Text: "two"})
		if err != nil || result != turnqueue.SteerOutcomeJoined {
			t.Fatalf("steer: %q, %v", result, err)
		}
	}
	chat.release()
	waitFor(t, "owner drained", s.findQueue(id).Idle)
	if len(chat.offered) != 2 || chat.count() != 1 {
		t.Fatalf("prompts=%v steers=%d", chat.snapshot(), len(chat.offered))
	}
	var receipts []turnqueueschema.ChatReceipt
	if err := s.db.Where("session_id = ?", id).Find(&receipts).Error; err != nil {
		t.Fatal(err)
	}
	if len(receipts) != 2 || receipts[0].TurnID == receipts[1].TurnID {
		t.Fatalf("expected independent receipts: %+v", receipts)
	}
	for _, receipt := range receipts {
		if receipt.SteerOutcome != string(turnqueue.SteerOutcomeJoined) || receipt.RequestID == receipt.TurnID {
			t.Fatalf("invalid internal receipt: %+v", receipt)
		}
	}
}
