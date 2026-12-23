package session

import (
	"errors"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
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

func TestPeerReadsQueueWithoutTakingOwnership(t *testing.T) {
	owner, row := readySource(t)
	agent := newRestoreChat(true)
	owner.SetChatterForTest(agent)
	peer, _ := newSiblingController(t, owner)
	peer.RestoreQueuedTurns()
	send := func(text string) string {
		t.Helper()
		ack, err := owner.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{ClientMessageID: text, Text: text})
		if err != nil {
			t.Fatal(err)
		}
		return ack.UserMsgID
	}
	first := send("first")
	drain := sync.OnceFunc(func() {
		close(agent.release)
		waitFor(t, "owner queue drained", owner.findQueue(row.ID).Idle)
	})
	defer drain()
	waitFor(t, "first turn dispatched", func() bool { return len(agent.seen()) == 1 })
	second, third := send("second"), send("third")
	checkViews := func(busy bool, waiting int) {
		t.Helper()
		v, err := peer.Get(t.Context(), row.ID, row.UserID)
		if err != nil || v.Busy != busy || v.Waiting != waiting {
			t.Errorf("peer detail = %+v, err = %v", v, err)
		}
		list, err := peer.List(t.Context(), row.UserID, "")
		if err != nil || len(list) != 1 || list[0].Busy != busy || list[0].Waiting != waiting {
			t.Errorf("peer list = %+v, err = %v", list, err)
		}
	}
	checkViews(true, 2)
	order := []string{third, second}
	checkConflict := func(ids []string, code apperr.Code) {
		t.Helper()
		for _, service := range []*Service{owner, peer} {
			err := service.ReorderQueued(row.ID, row.UserID, ids)
			conflict, ok := errors.AsType[*apperr.Error](err)
			if !ok || conflict.Status != http.StatusConflict || conflict.Code != code {
				t.Errorf("peer=%v expected 409 %s, got %+v", service == peer, code, err)
			}
		}
	}
	checkConflict(nil, conversationcodes.QueueOrderRequired)
	checkConflict([]string{second, second}, conversationcodes.QueueOrderDuplicate)
	if err := peer.ReorderQueued(row.ID, row.UserID, order); err != nil {
		t.Fatal(err)
	}
	frames, unsubscribe, err := peer.Subscribe(row.ID, row.UserID, -1, "")
	if err != nil {
		t.Fatal(err)
	}
	defer unsubscribe()
	checkQueueFrame(t, frames, first, third, second)
	checkConflict([]string{second}, apperr.RequestConflict)
	if err := peer.ReorderQueued(row.ID, row.UserID, []string{second, third}); err != nil {
		t.Fatal(err)
	}
	checkQueueFrame(t, frames, first, second, third)
	if err := owner.ReorderQueued(row.ID, row.UserID, order); err != nil {
		t.Fatal(err)
	}
	checkQueueFrame(t, frames, first, third, second)
	drain()
	checkPeerDrain(t, frames, first, third, second)
	checkViews(false, 0)
	if got := agent.seen(); !slices.Equal(got, []string{"first", "third", "second"}) {
		t.Fatalf("delivered prompts = %v", got)
	}
}

func checkQueueFrame(t *testing.T, frames <-chan turnqueue.Event, active string, waiting ...string) {
	t.Helper()
	checkPeerFrame(t, frames, active, "first", waiting...)
}

func nextPeerSnapshot(t *testing.T, frames <-chan turnqueue.Event, deadline <-chan time.Time) turnqueue.Event {
	t.Helper()
	for {
		select {
		case e, open := <-frames:
			if !open {
				t.Fatal("peer stream closed before snapshot")
			}
			if e.Event == turnqueue.EventQueueState {
				return e
			}
			if e.Seq < 0 {
				t.Fatalf("unordered peer event %v", e)
			}
		case <-deadline:
			t.Fatal("timed out waiting for peer snapshot")
		}
	}
}

func checkPeerFrame(t *testing.T, frames <-chan turnqueue.Event, active, clientID string, waiting ...string) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		e := nextPeerSnapshot(t, frames, deadline)
		items, ok := e.Payload["items"].([]map[string]any)
		head, _ := e.Payload["activeItem"].(map[string]any)
		// A peer can poll between enqueue and claim. Validate that the
		// pending turn matches, then still require its active snapshot.
		if active != "" && len(waiting) == 0 && pendingPeerTurn(e, items, active, clientID) {
			continue
		}
		if !ok || len(items) != len(waiting) ||
			e.Payload["waiting"] != len(waiting) || e.Payload["busy"] != (active != "") ||
			(active != "" && (head["id"] != active || head["clientMessageId"] != clientID)) {
			t.Fatalf("unexpected peer snapshot: %v", e.Payload)
		}
		for i, id := range waiting {
			if items[i]["id"] != id || items[i]["text"] == "" {
				t.Fatalf("waiter %d = %v", i, items[i])
			}
		}
		return
	}
}

func pendingPeerTurn(e turnqueue.Event, items []map[string]any, id, clientID string) bool {
	return e.Payload["busy"] == false && e.Payload["activeItem"] == nil &&
		e.Payload["waiting"] == 1 && len(items) == 1 && items[0]["id"] == id &&
		items[0]["clientMessageId"] == clientID && items[0]["text"] != ""
}

// A peer polls storage and can observe the worker between any two turns.
// Every snapshot must be an ordered suffix of the last one, ending empty.
func checkPeerDrain(t *testing.T, frames <-chan turnqueue.Event, remaining ...string) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for len(remaining) > 0 {
		e := nextPeerSnapshot(t, frames, deadline)
		items := queueSnapshotItems(t, e)
		if len(items) > len(remaining) {
			t.Fatalf("draining queue grew: %v", e.Payload)
		}
		remaining = remaining[len(remaining)-len(items):]
		for i, id := range remaining {
			if items[i]["id"] != id || items[i]["text"] == "" {
				t.Fatalf("expected remaining turns %v, got %v", remaining, e.Payload)
			}
		}
	}
}

func checkActiveDrain(t *testing.T, frames <-chan turnqueue.Event, id, clientID string) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		e := nextPeerSnapshot(t, frames, deadline)
		items := queueSnapshotItems(t, e)
		if len(items) == 0 {
			return
		}
		if e.Payload["waiting"] != 0 || len(items) != 1 || items[0]["id"] != id || items[0]["clientMessageId"] != clientID {
			t.Fatalf("active turn changed before drain: %v", e.Payload)
		}
	}
}

func TestPeerSubscriptionSurvivesIdleAndDrain(t *testing.T) {
	owner, row := readySource(t)
	peer, _ := newSiblingController(t, owner)
	peer.RestoreQueuedTurns()
	frames, unsubscribe, err := peer.Subscribe(row.ID, row.UserID, -1, "")
	if err != nil {
		t.Fatal(err)
	}
	defer unsubscribe()
	checkQueueFrame(t, frames, "")
	for _, key := range []string{"first", "second"} {
		agent := newRestoreChat(true)
		owner.SetChatterForTest(agent)
		ack, err := owner.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{Text: key, ClientMessageID: key})
		if err != nil {
			t.Fatal(err)
		}
		drain := sync.OnceFunc(func() {
			close(agent.release)
			waitFor(t, "owner queue drained", owner.findQueue(row.ID).Idle)
		})
		defer drain()
		waitFor(t, "owner running", func() bool { return len(agent.seen()) == 1 })
		checkPeerFrame(t, frames, ack.UserMsgID, key)
		if peer.ActiveCount() != 0 {
			t.Fatal("observation started a worker")
		}
		drain()
		// The peer may observe the persisted reply before the worker releases
		// its active turn. Only the same turn followed by an empty queue is valid.
		checkActiveDrain(t, frames, ack.UserMsgID, key)
	}
}

func TestPeerSubscriptionDetectsChangesBetweenEmptyQueues(t *testing.T) {
	for _, change := range []string{"short turn", "close idle"} {
		t.Run(change, func(t *testing.T) {
			owner, row := readySource(t)
			peer, _ := newSiblingController(t, owner)
			frames, cancel, err := peer.Subscribe(row.ID, row.UserID, -1, "")
			if err != nil {
				t.Fatal(err)
			}
			defer cancel()
			checkQueueFrame(t, frames, "")
			field := "sessionChanged"
			if change == "short turn" {
				field = "historyChanged"
				owner.SetChatterForTest(newRestoreChat(false))
				if _, err := owner.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: "short"}); err != nil {
					t.Fatal(err)
				}
				waitFor(t, "short turn persisted", owner.findQueue(row.ID).Idle)
				if history, err := peer.Messages(row.ID, row.UserID); err != nil || len(history) != 2 {
					t.Fatalf("history length %d: %v", len(history), err)
				}
			} else if _, err := owner.Close(t.Context(), row.ID, row.UserID); err != nil {
				t.Fatal(err)
			}
			checkIdlePeerUpdate(t, frames, field)
			if peer.ActiveCount() != 0 {
				t.Fatal("subscription started a worker")
			}
		})
	}
}

func checkIdlePeerUpdate(t *testing.T, frames <-chan turnqueue.Event, field string) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case frame, ok := <-frames:
			if !ok {
				t.Fatalf("subscription ended without %s", field)
			}
			if frame.Payload[field] == true && frame.Payload["busy"] == false {
				return
			}
		case <-deadline:
			t.Fatalf("no %s notification", field)
		}
	}
}

func TestPeerSubscriptionEndsAfterPermanentDeletion(t *testing.T) {
	owner, row := readySource(t)
	peer, _ := newSiblingController(t, owner)
	frames, cancel, err := peer.Subscribe(row.ID, row.UserID, -1, "")
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	checkQueueFrame(t, frames, "")
	if _, err := owner.Close(t.Context(), row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	if err := owner.Delete(t.Context(), row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	checkIdlePeerUpdate(t, frames, "sessionDeleted")
	select {
	case _, ok := <-frames:
		if ok {
			t.Fatal("expected subscription to end")
		}
	case <-time.After(time.Second):
		t.Fatal("subscription did not end")
	}
	if peer.ActiveCount() != 0 {
		t.Fatal("subscription started a worker")
	}
}

func TestPeerResumesOnlyUnseenFrames(t *testing.T) {
	owner, row := readySource(t)
	agent := newRestoreChat(true)
	owner.SetChatterForTest(agent)
	if _, err := owner.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{ClientMessageID: "cursor-replay", Text: "resume"}); err != nil {
		t.Fatal(err)
	}
	defer func() { close(agent.release); waitFor(t, "drained chat", owner.findQueue(row.ID).Idle) }()
	waitFor(t, "owner running", func() bool { return len(agent.seen()) == 1 })
	stream := owner.lookup(row.ID).stream
	stream.Acp([]byte(`{"text":"seen"}`))
	frames, stop, err := owner.Subscribe(row.ID, row.UserID, -1, "")
	if err != nil {
		t.Fatal(err)
	}
	head := <-frames
	stop()
	streamID, ok := head.Payload["streamId"].(string)
	if !ok || streamID == "" || head.Seq < 1 {
		t.Fatalf("missing cursor: %v", head)
	}
	stream.Acp([]byte(`{"text":"unseen"}`))
	peer, _ := newSiblingController(t, owner)
	remote, release, err := peer.Subscribe(row.ID, row.UserID, head.Seq, streamID)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if first := <-remote; first.Payload["streamId"] != streamID || first.Seq != head.Seq+1 {
		t.Fatalf("discontinuous snapshot: %v", first)
	}
	select {
	case next := <-remote:
		if next.Seq != head.Seq+1 || string(next.Data) != `{"text":"unseen"}` {
			t.Fatalf("duplicate or missing frame: %v", next)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("missing peer replay")
	}
	if peer.ActiveCount() != 0 {
		t.Fatal("cursor replay took the execution lease")
	}
}

func queueSnapshotItems(t *testing.T, e turnqueue.Event) []map[string]any {
	t.Helper()
	items, ok := e.Payload["items"].([]map[string]any)
	head, active := e.Payload["activeItem"].(map[string]any)
	if !ok || e.Payload["busy"] != active || e.Payload["waiting"] != len(items) {
		t.Fatalf("invalid peer snapshot: %v", e.Payload)
	}
	if active {
		items = append([]map[string]any{head}, items...)
	}
	return items
}
