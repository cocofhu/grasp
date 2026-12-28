package session

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"

	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
)

// Hold the old worker after the FIFO has activated the turn but before the
// sandbox is ready. The replacement service uses the original residents.
type handoffPreparationGate struct {
	ConversationResidents
	entered atomic.Bool
	release chan struct{}
}

func (g *handoffPreparationGate) Wake(ctx context.Context, _ uint) error {
	g.entered.Store(true)
	<-ctx.Done()
	if g.release != nil {
		<-g.release
	}
	return ctx.Err()
}

func TestCancelIsDurableBeforeOldWorkerExits(t *testing.T) {
	s, source := readySource(t)
	setGrants(t, s, "send_message")
	gate := &handoffPreparationGate{ConversationResidents: s.sbx, release: make(chan struct{})}
	old := New(s.db, gate, s.agents, s.repositories)
	old.SetProjects(s.projects, s.env)
	old.SetChatterForTest(newRestoreChat(false))
	target := runWorkspaceTool(t, old.firstTurnFixture, source, map[string]any{"agentName": source.AgentName, "prompt": "cancel now"})
	id := target.TargetSessionID
	queue := old.findQueue(id)
	defer func() {
		close(gate.release)
		queue.Cancel(true)
		waitFor(t, "old worker cleanup", queue.Idle)
	}()
	waitFor(t, "preparation", gate.entered.Load)
	restore := injectConversationRestoreFailure(t, s.db, "stop")
	err := cancelFixtureTurn(t, old, id, source.UserID, fixtureTurnID(t, old, id))
	restore()
	if err == nil {
		t.Fatal("failed checkpoint acknowledged")
	}
	if err := s.db.Exec(`CREATE TRIGGER skip_stop BEFORE UPDATE OF status ON conversation_messages
		BEGIN SELECT RAISE(IGNORE); END`).Error; err != nil {
		t.Fatal(err)
	}
	err = cancelFixtureTurn(t, old, id, source.UserID, fixtureTurnID(t, old, id))
	if dropErr := s.db.Exec("DROP TRIGGER skip_stop").Error; dropErr != nil {
		t.Fatal(dropErr)
	}
	if err == nil {
		t.Fatal("skipped checkpoint acknowledged")
	}
	if err := cancelFixtureTurn(t, old, id, source.UserID, fixtureTurnID(t, old, id)); err != nil {
		t.Fatal(err)
	}
	restarted := New(s.db, s.sbx, s.agents, s.repositories)
	restarted.SetProjects(s.projects, s.env)
	after := newRestoreChat(false)
	restarted.SetChatterForTest(after)
	restarted.RestoreQueuedTurns()
	rows, err := restarted.Messages(id, source.UserID)
	if err != nil || len(rows) == 0 || rows[0].Status != messageapi.ConversationMessageStatusStopped ||
		restarted.findQueue(id) != nil || len(after.seen()) != 0 || queue.Ready() {
		t.Fatalf("cancelled request was replayed or not settled: %+v, %v", rows, err)
	}
}

func TestHandoffRestartAfterActivation(t *testing.T) {
	for _, tc := range []struct {
		name             string
		dispatched, stop bool
	}{
		{name: "preparing"},
		{name: "dispatched", dispatched: true},
		{name: "stopped during preparation", stop: true},
	} {
		t.Run(tc.name, func(t *testing.T) { checkHandoffRestart(t, tc.dispatched, tc.stop) })
	}
}

func checkHandoffRestart(t *testing.T, dispatched, stop bool) {
	t.Helper()
	s, source := readySource(t)
	setGrants(t, s, "send_message")
	gate := &handoffPreparationGate{ConversationResidents: s.sbx}
	residents := s.sbx
	if !dispatched {
		residents = gate
	}
	old := New(s.db, residents, s.agents, s.repositories)
	old.SetProjects(s.projects, s.env)
	before := newRestoreChat(true)
	old.SetChatterForTest(before)
	const prompt = "review after activation"
	args := map[string]any{"requestId": "activation", "agentName": source.AgentName, "prompt": prompt}
	target := runWorkspaceTool(t, old.firstTurnFixture, source, args)
	id := target.TargetSessionID
	queue := old.findQueue(id)
	if queue == nil {
		t.Fatalf("handoff did not create a worker: %+v", target)
	}
	t.Cleanup(func() {
		queue.Cancel(true)
		waitFor(t, "old worker cleanup", queue.Idle)
	})
	if dispatched {
		waitFor(t, "agent received the handoff", func() bool { return len(before.seen()) == 1 })
	} else {
		waitFor(t, "handoff preparing", gate.entered.Load)
	}
	store := old.runtime.PendingStore()
	saved, _, err := store.Load()
	if err != nil || len(saved[id]) != 1 || !saved[id][0].Started {
		t.Fatalf("missing active handoff: %+v, %v", saved[id], err)
	}
	var turn conversationTurn
	if err := json.Unmarshal(saved[id][0].Payload, &turn); err != nil || !turn.ResumeStartedAt.IsZero() || (turn.HandoffContextID == nil) != dispatched {
		t.Fatalf("wrong dispatch marker for dispatched=%t: %+v, %v", dispatched, turn, err)
	}
	if stop {
		if err := cancelFixtureTurn(t, old, id, source.UserID, fixtureTurnID(t, old, id)); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "cancelled preparation", queue.Idle)
		// Simulate an exit after the stopped reply but before FIFO cleanup.
		if err := store.Save(id, saved[id]); err != nil {
			t.Fatal(err)
		}
	}

	restarted := New(s.db, s.sbx, s.agents, s.repositories)
	restarted.SetProjects(s.projects, s.env)
	after := newRestoreChat(false)
	restarted.SetChatterForTest(after)
	leaveAbandonedHead(t, old, id)
	restarted.RestoreQueuedTurns()
	restarted.RestoreQueuedTurns()
	if replay := runWorkspaceTool(t, restarted.firstTurnFixture, source, args); replay != target {
		t.Fatalf("retry changed the target: %+v, want %+v", replay, target)
	}
	if q := restarted.findQueue(id); q != nil {
		waitFor(t, "restored handoff", q.Idle)
	}
	if !dispatched && !stop {
		assertCompletedHandoff(t, restarted, id, source.UserID, prompt, append(before.seen(), after.seen()...))
		return
	}
	assertSettledHandoffRows(t, s.db, 1, 1)
	rows, err := restarted.Messages(id, source.UserID)
	if err != nil || len(rows) != 2 || rows[0].ID != turn.ID || rows[0].Status != messageapi.ConversationMessageStatusStopped ||
		rows[1].TurnID != turn.ID || rows[1].Status != messageapi.ConversationMessageStatusStopped || len(after.seen()) != 0 {
		t.Fatalf("replayed a stopped or dispatched turn: %v, %+v, %v", after.seen(), rows, err)
	}
}

type pausedHandoff struct {
	ConversationResidents
	entered, release chan struct{}
}

func (g *pausedHandoff) Wake(ctx context.Context, id uint) error {
	select {
	case <-g.release:
	default:
		close(g.entered)
		<-g.release
	}
	return g.ConversationResidents.Wake(ctx, id)
}

func TestOverlappingControllersDispatchOnce(t *testing.T) {
	s, source := readySource(t)
	setGrants(t, s, "send_message")
	gate := &pausedHandoff{s.sbx, make(chan struct{}), make(chan struct{})}
	old := New(s.db, gate, s.agents, s.repositories)
	old.SetProjects(s.projects, s.env)
	before, after := newRestoreChat(false), newRestoreChat(true)
	old.SetChatterForTest(before)
	target := runWorkspaceTool(t, old.firstTurnFixture, source, map[string]any{"agentName": source.AgentName, "prompt": "review"})
	id := target.TargetSessionID
	release := sync.OnceFunc(func() { close(gate.release) })
	defer release()
	waitFor(t, "first controller preparing", func() bool {
		select {
		case <-gate.entered:
			return true
		default:
			return false
		}
	})
	restarted := New(s.db, s.sbx, s.agents, s.repositories)
	restarted.SetProjects(s.projects, s.env)
	restarted.SetChatterForTest(after)
	resumed := sync.OnceFunc(func() { close(after.release) })
	defer resumed()
	leaveAbandonedHead(t, old, id)
	restarted.RestoreQueuedTurns()
	waitFor(t, "second controller dispatched", func() bool { return len(after.seen()) == 1 })
	release()
	waitFor(t, "superseded controller retired", old.findQueue(id).Idle)
	if n, active := pendingTurnCount(t, restarted, id); n != 1 || active != 1 || len(before.seen()) != 0 {
		t.Fatalf("stale dispatch %v, remaining %d/%d", before.seen(), n, active)
	}
	// A retired controller can append to the new owner's queue. It cannot
	// replace the winning turn or dispatch the input locally.
	if _, err := old.SendWithReferences(id, source.UserID, "must not replace winner", nil, nil); err != nil {
		t.Fatal(err)
	}
	view := restarted.findQueue(id).View()
	if len(view.Pending) != 1 || view.Pending[0].Text != "must not replace winner" || len(before.seen()) != 0 {
		t.Fatal("input was not appended to the winning controller's queue")
	}
	if err := old.RemoveQueued(id, source.UserID, view.Pending[0].ID); err != nil {
		t.Fatal(err)
	}
	resumed()
	waitFor(t, "winner completed", restarted.findQueue(id).Idle)
	// Removing the follow-up must preserve its receipt as well as the handoff's.
	assertSettledHandoffRows(t, s.db, 1, 2)
	assertHandoffTranscript(t, restarted, id, source.UserID, "review", after.seen())
}

func TestOtherControllerCancelsBeforeAndAfterHandoffDispatch(t *testing.T) {
	for _, mode := range []string{"absent", "idle", "dispatched"} {
		t.Run(mode, func(t *testing.T) {
			checkOtherControllerCancel(t, mode)
		})
	}
}

func checkOtherControllerCancel(t *testing.T, mode string) {
	t.Helper()
	s, source := readySource(t)
	setGrants(t, s, "send_message")
	gate := &pausedHandoff{s.sbx, make(chan struct{}), make(chan struct{})}
	owner := New(s.db, gate, s.agents, s.repositories)
	owner.SetProjects(s.projects, s.env)
	chat := newRestoreChat(true)
	owner.SetChatterForTest(chat)
	other := New(s.db, s.sbx, s.agents, s.repositories)
	other.SetProjects(s.projects, s.env)
	other.RestoreQueuedTurns()

	release := sync.OnceFunc(func() { close(gate.release) })
	finish := sync.OnceFunc(func() { close(chat.release) })
	defer release()
	defer finish()
	target := runWorkspaceTool(t, owner.firstTurnFixture, source, map[string]any{"agentName": source.AgentName, "prompt": "review"})
	id := target.TargetSessionID
	waitFor(t, "owner preparing", func() bool {
		select {
		case <-gate.entered:
			return true
		default:
			return false
		}
	})
	if mode == "idle" {
		other.runtime.Acquire(id)
		checkRejectedCancel(t, other, id, source.UserID)
	}
	if mode == "dispatched" {
		release()
		waitFor(t, "owner dispatched", func() bool { return len(chat.seen()) == 1 })
		if err := cancelFixtureTurn(t, other, id, source.UserID, fixtureTurnID(t, other, id)); err != nil {
			t.Fatalf("remote cancellation failed: %v", err)
		}
		finish()
		waitFor(t, "owner finished", owner.findQueue(id).Idle)
		rows, err := other.Messages(id, source.UserID)
		if err != nil || len(rows) != 2 || rows[1].Status != messageapi.ConversationMessageStatusStopped || len(chat.seen()) != 1 {
			t.Fatalf("remote cancellation was not settled: %+v, %v", rows, err)
		}
		return
	}
	if err := cancelFixtureTurn(t, other, id, source.UserID, fixtureTurnID(t, other, id)); err != nil {
		t.Fatal(err)
	}
	if n, _ := pendingTurnCount(t, other, id); n != 0 {
		t.Fatalf("cancel left %d pending turns", n)
	}
	release()
	finish()
	waitFor(t, "stale owner retired", owner.findQueue(id).Idle)
	rows, err := other.Messages(id, source.UserID)
	if err != nil || len(rows) == 0 || rows[0].Status != messageapi.ConversationMessageStatusStopped || len(chat.seen()) != 0 {
		t.Fatalf("cancelled input was dispatched or not stopped: %v, %+v, %v", chat.seen(), rows, err)
	}
	if _, err := owner.SendWithReferences(id, source.UserID, "follow up", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "follow up completed", owner.findQueue(id).Idle)
	if got := chat.seen(); len(got) != 1 {
		t.Fatalf("follow up dispatches: %v", got)
	}
}

func checkRejectedCancel(t *testing.T, other *Service, id, user string) {
	t.Helper()
	if err := other.db.Exec(`CREATE TRIGGER skip_cancel BEFORE DELETE ON chat_pending_turns
					BEGIN SELECT RAISE(IGNORE); END`).Error; err != nil {
		t.Fatal(err)
	}
	err := cancelFixtureTurn(t, other, id, user, fixtureTurnID(t, other, id))
	if dropErr := other.db.Exec("DROP TRIGGER skip_cancel").Error; dropErr != nil {
		t.Fatal(dropErr)
	}
	if err == nil {
		t.Fatal("acknowledged an uncommitted cancellation")
	}
	rows, err := other.Messages(id, user)
	if err != nil || len(rows) == 0 || rows[0].Status == messageapi.ConversationMessageStatusStopped {
		t.Fatalf("failed cancellation changed the transcript: %+v, %v", rows, err)
	}
}
