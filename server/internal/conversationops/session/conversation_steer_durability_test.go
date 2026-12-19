package session

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

func TestConversationSteerRequiresDurableIntent(t *testing.T) {
	chat := &steerChat{gateChat: newGateChat(true), status: sandbox.SteerDeclined}
	var fail atomic.Bool
	conversation, db, id := newConversationForQueueEdit(t, chat, func() bool { return fail.Swap(false) })
	two := queueBehindRunningTurn(t, conversation, id, chat.gateChat)
	fail.Store(true)
	out, err := conversation.SteerQueued(t.Context(), id, "alice", two)
	if !errors.Is(err, chatsession.ErrPendingSave) || out != chatsession.SteerOutcomeUnset || len(chat.steered()) != 0 {
		t.Fatalf("steer = %q %v; offered = %v", out, err, chat.steered())
	}
	view := conversation.findQueue(id).View()
	if len(view.SteerMarks) != 0 || len(view.Pending) != 1 || view.Pending[0].SteerTargetID != "" {
		t.Fatal("failed claim changed the queue")
	}
	assertRestoredPrompts(t, restoredQueuePrompts(t, conversation, db, id), []string{"two"})
}

// Hold both the active turn and the bridge's reply independently. This lets
// other edits save the whole FIFO after delivery starts and before it finishes.
type heldSteerChat struct {
	*gateChat
	offered chan string
	reply   chan sandbox.SteerStatus
}

func (c *heldSteerChat) Steer(ctx context.Context, _ uint, text string, _ []models.PromptImage) (sandbox.SteerStatus, error) {
	c.offered <- text
	select {
	case result := <-c.reply:
		return result, nil
	case <-ctx.Done():
		return sandbox.SteerFailed, ctx.Err()
	}
}

type steerRecoveryCase struct {
	name     string
	status   sandbox.SteerStatus
	failures int32
	outcome  chatsession.SteerOutcome
	want     []string
}

func TestConversationSteerRecoveryAcrossQueueEdits(t *testing.T) {
	for _, tc := range []steerRecoveryCase{
		{"joined", sandbox.SteerDelivered, 0, chatsession.SteerOutcomeJoined, []string{"three"}},
		{"failed joined cleanup", sandbox.SteerDelivered, 3, chatsession.SteerOutcomeJoined, []string{"three"}},
		{"declined", sandbox.SteerDeclined, 0, chatsession.SteerOutcomeQueued, []string{"two", "three"}},
		{"rejected and promotion failed", sandbox.SteerUnsupported, 1, chatsession.SteerOutcomeUnset, []string{"three", "two"}},
	} {
		t.Run(tc.name, tc.run)
	}
}

func (tc steerRecoveryCase) run(t *testing.T) {
	chat := &heldSteerChat{gateChat: newGateChat(true), offered: make(chan string, 1), reply: make(chan sandbox.SteerStatus, 1)}
	var failures atomic.Int32
	conversation, db, id := newConversationForQueueEdit(t, chat, func() bool { return failures.Load() > 0 && failures.Add(-1) >= 0 })
	two := queueBehindRunningTurn(t, conversation, id, chat.gateChat)
	queue := conversation.findQueue(id)
	before := queue.View()
	var outcome chatsession.SteerOutcome
	var err error
	done := make(chan struct{})
	go func() {
		defer close(done)
		outcome, err = conversation.SteerQueued(t.Context(), id, "alice", two)
	}()
	select {
	case text := <-chat.offered:
		if text != "two" {
			t.Fatalf("offered %q", text)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no offer")
	}
	assertStoredSteerTarget(t, conversation, id, two, before.Active.ID)
	if err := conversation.RemoveQueued(id, "alice", two); err != chatsession.ErrRemoveActive {
		t.Fatalf("withdrawing a claimed input: %v", err)
	}
	if before.Pending[0].SteerTargetID != "" {
		t.Fatal("steer mutated a previously published snapshot")
	}
	if _, err := conversation.SendWithReferences(id, "alice", "three", nil, nil); err != nil {
		t.Fatal(err)
	}
	three := queue.View().Pending[1].ID
	if err := conversation.ReorderQueued(id, "alice", []string{three, two}); err != nil {
		t.Fatal(err)
	}
	assertStoredSteerTarget(t, conversation, id, two, before.Active.ID)

	failures.Store(tc.failures)
	chat.reply <- tc.status
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("steer did not settle")
	}
	var wantErr error
	if tc.outcome == chatsession.SteerOutcomeUnset {
		wantErr = chatsession.ErrPendingSave
	}
	if !errors.Is(err, wantErr) || outcome != tc.outcome || failures.Load() != 0 {
		t.Fatalf("steer=%q %v failures left=%d", outcome, err, failures.Load())
	}
	if tc.status == sandbox.SteerDelivered && tc.failures > 0 {
		assertStoredSteerTarget(t, conversation, id, two, before.Active.ID)
	}
	var live []string
	for _, q := range queue.View().Pending {
		if q.SteerTargetID != "" {
			t.Fatal("handed-back item kept its delivery intent")
		}
		live = append(live, q.Text)
	}
	if !slices.Equal(live, tc.want) || queue.CancelRequested() {
		t.Fatalf("pending=%v cancel requested=%t", live, queue.CancelRequested())
	}
	assertRestoredPrompts(t, restoredQueuePrompts(t, conversation, db, id), tc.want)
}

func assertStoredSteerTarget(t *testing.T, conversation *ConversationService, id, itemID, targetID string) {
	t.Helper()
	sessions, _, err := conversation.runtime.PendingStore().Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range sessions[id] {
		if row.ID != itemID {
			continue
		}
		var q conversationTurn
		if err := json.Unmarshal(row.Payload, &q); err != nil {
			t.Fatal(err)
		}
		if row.Started || q.SteerTargetID != targetID {
			t.Fatalf("started=%t target=%q, want unstarted with target %q", row.Started, q.SteerTargetID, targetID)
		}
		return
	}
	t.Fatalf("missing pending row %q", itemID)
}

func assertRestoredPrompts(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("restored %v, want %v", got, want)
	}
	for i, text := range want {
		if !strings.HasSuffix(got[i], text) {
			t.Fatalf("restored %v, want %v", got, want)
		}
	}
}
