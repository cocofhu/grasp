package session

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

func TestPeerSeesSteerProgress(t *testing.T) {
	chat := &heldSteerChat{gateChat: newGateChat(true), offered: make(chan string, 1), reply: make(chan gateway.SteerStatus, 1)}
	defer chat.release()
	owner, id := startSteerConversation(t, chat)
	peer, _ := newSiblingController(t, owner)
	two := queueBehindRunningTurn(t, owner, id, chat.gateChat)
	subscribe := func() (<-chan turnqueue.Event, func()) {
		t.Helper()
		frames, stop, err := peer.Subscribe(id, "alice", -1, "")
		if err != nil {
			t.Fatal(err)
		}
		return frames, stop
	}
	waitMark := func(frames <-chan turnqueue.Event, want turnqueue.SteerMark, first bool) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			e := nextPeerSnapshot(t, frames, deadline)
			items := queueSnapshotItems(t, e)
			if len(items) != 2 || items[1]["id"] != two {
				t.Fatalf("unexpected snapshot %v", e.Payload)
			}
			if items[1]["steer"] == string(want) {
				return
			}
			if first {
				t.Fatalf("want %q on subscribe, got %v", want, items[1])
			}
		}
	}
	live, stop := subscribe()
	defer stop()
	nextPeerSnapshot(t, live, time.After(5*time.Second))
	done := make(chan error, 1)
	go func() {
		out, err := owner.SteerQueued(t.Context(), id, "alice", two)
		if err == nil && out != turnqueue.SteerOutcomeQueued {
			err = errors.New("steer was not queued")
		}
		done <- err
	}()
	select {
	case <-chat.offered:
	case <-time.After(5 * time.Second):
		t.Fatal("no offer")
	}
	for _, mark := range []turnqueue.SteerMark{turnqueue.SteerMarkPending, turnqueue.SteerMarkQueued} {
		waitMark(live, mark, false)
		frames, cancel := subscribe()
		waitMark(frames, mark, true)
		cancel()
		if mark == turnqueue.SteerMarkPending {
			chat.reply <- gateway.SteerDeclined
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestConversationSteerRequiresDurableIntent(t *testing.T) {
	chat := &steerChat{gateChat: newGateChat(true), status: gateway.SteerDeclined}
	var fail atomic.Bool
	conversation, db, id := newConversationForQueueEdit(t, chat, func() bool { return fail.Swap(false) })
	two := queueBehindRunningTurn(t, conversation, id, chat.gateChat)
	fail.Store(true)
	out, err := conversation.SteerQueued(t.Context(), id, "alice", two)
	if !errors.Is(err, turnqueue.ErrPendingSave) || out != turnqueue.SteerOutcomeUnset || len(chat.steered()) != 0 {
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
	reply   chan gateway.SteerStatus
}

func (c *heldSteerChat) Steer(ctx context.Context, _ uint, text string, _ []blob.PromptImage) (gateway.SteerStatus, error) {
	c.offered <- text
	select {
	case result := <-c.reply:
		return result, nil
	case <-ctx.Done():
		return gateway.SteerFailed, ctx.Err()
	}
}

type steerRecoveryCase struct {
	name     string
	status   gateway.SteerStatus
	failures int32
	outcome  turnqueue.SteerOutcome
	want     []string
}

func TestInlineSteerReceiptSurvivesConcurrentRetryAndDrain(t *testing.T) {
	for _, tc := range []struct {
		status gateway.SteerStatus
		want   turnqueue.SteerOutcome
		total  int
	}{
		{gateway.SteerDelivered, turnqueue.SteerOutcomeJoined, 1},
		{gateway.SteerDeclined, turnqueue.SteerOutcomeQueued, 2},
		{gateway.SteerNoTurn, turnqueue.SteerOutcomeNext, 2},
	} {
		t.Run(string(tc.want), func(t *testing.T) {
			checkInlineSteerRetry(t, tc.status, tc.want, tc.total)
		})
	}
}

func checkInlineSteerRetry(t *testing.T, status gateway.SteerStatus, want turnqueue.SteerOutcome, total int) {
	t.Helper()
	chat := &heldSteerChat{gateChat: newGateChat(true), offered: make(chan string, 2), reply: make(chan gateway.SteerStatus, 2)}
	defer chat.release()
	owner, id := startSteerConversation(t, chat)
	peer, _ := newSiblingController(t, owner)
	if _, err := owner.SendWithReferences(id, "alice", "first", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "running", chat.started)
	input := conversationopsapi.TurnInput{Text: "extra", ClientMessageID: "same", Steer: true}
	type response struct {
		result turnqueue.SteerOutcome
		err    error
	}
	done := make(chan response, 2)
	submit := func(s *Service) {
		out, err := s.SubmitSteer(t.Context(), id, "alice", input)
		done <- response{out, err}
	}
	// Also cover a retry that observed no receipt initially, then
	// blocked on local preparation until the other controller won.
	var release func()
	if status == gateway.SteerDelivered {
		release = blockRetryBeforeEnqueue(t, peer, id, input.ClientMessageID, func() { submit(peer) })
	}
	go submit(owner)
	select {
	case <-chat.offered:
	case <-time.After(5 * time.Second):
		t.Fatal("missing delivery")
	}
	if release != nil {
		release()
	} else {
		go submit(peer)
	}
	select {
	case early := <-done:
		t.Fatalf("retry settled before the agent: %q %v", early.result, early.err)
	case <-time.After(100 * time.Millisecond):
	}
	chat.reply <- status
	for range 2 {
		select {
		case got := <-done:
			if got.err != nil || got.result != want {
				t.Fatalf("response=%+v want %s", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no steer response")
		}
	}
	chat.release()
	waitFor(t, "drain", owner.findQueue(id).Idle)
	again, err := peer.SubmitSteer(t.Context(), id, "alice", input)
	if err != nil || again != want || len(chat.offered) != 0 || chat.count() != total {
		t.Fatalf("after drain=%s err=%v offers left=%d prompts=%d", again, err, len(chat.offered), chat.count())
	}
}

func blockRetryBeforeEnqueue(t *testing.T, peer *Service, id, requestID string, submit func()) func() {
	t.Helper()
	row, err := peer.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	unlock, err := peer.sbx.LockRecovery(t.Context(), row.SandboxID)
	if err != nil {
		t.Fatal(err)
	}
	release := sync.OnceFunc(unlock)
	t.Cleanup(release)
	go submit()
	waitFor(t, "retry preparing", func() bool {
		receipt, err := peer.MessageReceipt(t.Context(), id, "alice", requestID)
		return err == nil && receipt.State == conversationopsapi.ReceiptUnknown
	})
	return release
}

func TestConversationSteerRecoveryAcrossQueueEdits(t *testing.T) {
	for _, tc := range []steerRecoveryCase{
		{"joined", gateway.SteerDelivered, 0, turnqueue.SteerOutcomeJoined, []string{"three"}},
		{"failed joined cleanup", gateway.SteerDelivered, 3, turnqueue.SteerOutcomeJoined, []string{"three"}},
		{"declined", gateway.SteerDeclined, 0, turnqueue.SteerOutcomeQueued, []string{"two", "three"}},
		{"rejected and promotion failed", gateway.SteerUnsupported, 1, turnqueue.SteerOutcomeUnset, []string{"three", "two"}},
	} {
		t.Run(tc.name, tc.run)
	}
}

func (tc steerRecoveryCase) run(t *testing.T) {
	chat := &heldSteerChat{gateChat: newGateChat(true), offered: make(chan string, 1), reply: make(chan gateway.SteerStatus, 1)}
	var failures atomic.Int32
	conversation, db, id := newConversationForQueueEdit(t, chat, func() bool { return failures.Load() > 0 && failures.Add(-1) >= 0 })
	two := queueBehindRunningTurn(t, conversation, id, chat.gateChat)
	queue := conversation.findQueue(id)
	before := queue.View()
	var outcome turnqueue.SteerOutcome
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
	if err := conversation.RemoveQueued(id, "alice", two); err != turnqueue.ErrRemoveActive {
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
	if tc.outcome == turnqueue.SteerOutcomeUnset {
		wantErr = turnqueue.ErrPendingSave
	}
	if !errors.Is(err, wantErr) || outcome != tc.outcome || failures.Load() != 0 {
		t.Fatalf("steer=%q %v failures left=%d", outcome, err, failures.Load())
	}
	if tc.status == gateway.SteerDelivered && tc.failures > 0 {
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

func assertStoredSteerTarget(t *testing.T, conversation *Service, id, itemID, targetID string) {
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

func TestJoinedInlineSteerSurvivesReceiptFailure(t *testing.T) {
	for _, outage := range []string{"first three writes", "until drain"} {
		t.Run(outage, func(t *testing.T) {
			owner, row := readySource(t)
			peer, _ := newSiblingController(t, owner)
			chat := &heldSteerChat{gateChat: newGateChat(true), offered: make(chan string, 2), reply: make(chan gateway.SteerStatus, 2)}
			defer chat.release()
			owner.SetChatterForTest(chat)
			var failed atomic.Int32
			var healthy atomic.Bool
			if err := owner.db.Callback().Update().Before("gorm:update").Register("test:receipt-offline", func(tx *gorm.DB) {
				if tx.Statement.Schema == nil || tx.Statement.Schema.Name != "ChatReceipt" || healthy.Load() {
					return
				}
				if outage == "until drain" || failed.Load() < 3 {
					failed.Add(1)
					_ = tx.AddError(errors.New("receipt offline"))
				}
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := owner.SendWithReferences(row.ID, row.UserID, "first", nil, nil); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "running", chat.started)
			input := conversationopsapi.TurnInput{Text: "extra", ClientMessageID: "repeat", Steer: true}
			chat.reply <- gateway.SteerDelivered
			result, err := owner.SubmitSteer(t.Context(), row.ID, row.UserID, input)
			healthy.Store(true)
			if result != turnqueue.SteerOutcomeJoined || failed.Load() < 3 {
				t.Fatalf("first result=%q error=%v failed writes=%d", result, err, failed.Load())
			}
			chat.release()
			waitFor(t, "drain", owner.findQueue(row.ID).Idle)
			got, err := peer.SubmitSteer(t.Context(), row.ID, row.UserID, input)
			if err != nil || got != turnqueue.SteerOutcomeJoined || len(chat.offered) != 1 || chat.count() != 1 {
				t.Fatalf("peer retry=%q error=%v offers=%d prompts=%d", got, err, len(chat.offered), chat.count())
			}
		})
	}
}

func TestShutdownPreservesUnansweredRemoteSteerIntent(t *testing.T) {
	chat := &heldSteerChat{gateChat: newGateChat(true), offered: make(chan string, 1), reply: make(chan gateway.SteerStatus, 1)}
	defer chat.release()
	owner, id := startSteerConversation(t, chat)
	peer, _ := newSiblingController(t, owner)
	two := queueBehindRunningTurn(t, owner, id, chat.gateChat)
	q := owner.findQueue(id)
	active, ok := q.Active()
	if !ok {
		t.Fatal("missing active turn")
	}
	done := make(chan error, 1)
	go func() {
		_, err := peer.SteerQueued(t.Context(), id, "alice", two)
		done <- err
	}()
	select {
	case <-chat.offered:
	case <-time.After(5 * time.Second):
		t.Fatal("missing remote steer")
	}
	owner.StopQueueEdits()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("unanswered steer was acknowledged")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("missing shutdown result")
	}
	assertStoredSteerTarget(t, owner, id, two, active.ID)
	chat.release()
	waitFor(t, "original turn drained", q.Idle)
	if chat.count() != 1 {
		t.Fatalf("unconfirmed steer was run again: %d calls", chat.count())
	}
}
