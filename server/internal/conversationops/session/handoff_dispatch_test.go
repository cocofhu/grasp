package session

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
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
	setGrants(t, s, "agent_handoff")
	gate := &handoffPreparationGate{ConversationResidents: s.sbx, release: make(chan struct{})}
	old := NewConversationService(s.db, gate, s.agents, s.repositories)
	old.SetProjects(s.projects, s.env)
	old.SetChatterForTest(newRestoreChat(false))
	target := runWorkspaceTool(t, old, source, "agent_handoff", map[string]any{"agentName": source.AgentName, "prompt": "cancel now"})
	id := target.TargetSessionID
	queue := old.findQueue(id)
	defer func() {
		close(gate.release)
		queue.Cancel(true)
		waitFor(t, "old worker cleanup", queue.Idle)
	}()
	waitFor(t, "preparation", gate.entered.Load)
	restore := injectConversationRestoreFailure(t, s.db, "stop")
	err := old.Cancel(id, source.UserID)
	restore()
	if err == nil {
		t.Fatal("failed checkpoint acknowledged")
	}
	if err := s.db.Exec(`CREATE TRIGGER skip_stop BEFORE UPDATE OF status ON conversation_messages
		BEGIN SELECT RAISE(IGNORE); END`).Error; err != nil {
		t.Fatal(err)
	}
	err = old.Cancel(id, source.UserID)
	if dropErr := s.db.Exec("DROP TRIGGER skip_stop").Error; dropErr != nil {
		t.Fatal(dropErr)
	}
	if err == nil {
		t.Fatal("skipped checkpoint acknowledged")
	}
	if err := old.Cancel(id, source.UserID); err != nil {
		t.Fatal(err)
	}
	restarted := NewConversationService(s.db, s.sbx, s.agents, s.repositories)
	restarted.SetProjects(s.projects, s.env)
	after := newRestoreChat(false)
	restarted.SetChatterForTest(after)
	restarted.RestoreQueuedTurns()
	rows, err := restarted.Messages(id, source.UserID)
	if err != nil || len(rows) == 0 || rows[0].Status != models.ConversationMessageStatusStopped ||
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
	setGrants(t, s, "agent_handoff")
	gate := &handoffPreparationGate{ConversationResidents: s.sbx}
	residents := s.sbx
	if !dispatched {
		residents = gate
	}
	old := NewConversationService(s.db, residents, s.agents, s.repositories)
	old.SetProjects(s.projects, s.env)
	before := newRestoreChat(true)
	old.SetChatterForTest(before)
	const prompt = "review after activation"
	args := map[string]any{"requestId": "activation", "agentName": source.AgentName, "prompt": prompt}
	target := runWorkspaceTool(t, old, source, "agent_handoff", args)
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
		if err := old.Cancel(id, source.UserID); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "cancelled preparation", queue.Idle)
		// Simulate an exit after the stopped reply but before FIFO cleanup.
		if err := store.Save(id, saved[id]); err != nil {
			t.Fatal(err)
		}
	}

	restarted := NewConversationService(s.db, s.sbx, s.agents, s.repositories)
	restarted.SetProjects(s.projects, s.env)
	after := newRestoreChat(false)
	restarted.SetChatterForTest(after)
	restarted.RestoreQueuedTurns()
	restarted.RestoreQueuedTurns()
	if replay := runWorkspaceTool(t, restarted, source, "agent_handoff", args); replay != target {
		t.Fatalf("retry changed the target: %+v, want %+v", replay, target)
	}
	if q := restarted.findQueue(id); q != nil {
		waitFor(t, "restored handoff", q.Idle)
	}
	if !dispatched && !stop {
		assertCompletedHandoff(t, restarted, id, source.UserID, prompt, append(before.seen(), after.seen()...))
		return
	}
	assertSettledHandoffRows(t, s.db, 1)
	rows, err := restarted.Messages(id, source.UserID)
	if err != nil || len(rows) != 2 || rows[0].ID != turn.ID || rows[0].Status != models.ConversationMessageStatusStopped ||
		rows[1].TurnID != turn.ID || rows[1].Status != models.ConversationMessageStatusStopped || len(after.seen()) != 0 {
		t.Fatalf("replayed a stopped or dispatched turn: %v, %+v, %v", after.seen(), rows, err)
	}
}

type pausedHandoff struct {
	ConversationResidents
	entered, release chan struct{}
}

func (g *pausedHandoff) Wake(ctx context.Context, id uint) error {
	close(g.entered)
	<-g.release
	return g.ConversationResidents.Wake(ctx, id)
}

func TestOverlappingControllersDispatchOnce(t *testing.T) {
	s, source := readySource(t)
	setGrants(t, s, "agent_handoff")
	gate := &pausedHandoff{s.sbx, make(chan struct{}), make(chan struct{})}
	old := NewConversationService(s.db, gate, s.agents, s.repositories)
	old.SetProjects(s.projects, s.env)
	before, after := newRestoreChat(false), newRestoreChat(true)
	old.SetChatterForTest(before)
	target := runWorkspaceTool(t, old, source, "agent_handoff", map[string]any{"agentName": source.AgentName, "prompt": "review"})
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
	restarted := NewConversationService(s.db, s.sbx, s.agents, s.repositories)
	restarted.SetProjects(s.projects, s.env)
	restarted.SetChatterForTest(after)
	resumed := sync.OnceFunc(func() { close(after.release) })
	defer resumed()
	restarted.RestoreQueuedTurns()
	waitFor(t, "second controller dispatched", func() bool { return len(after.seen()) == 1 })
	release()
	waitFor(t, "superseded controller retired", old.findQueue(id).Idle)
	if n, active := pendingTurnCount(t, restarted, id); n != 1 || active != 1 || len(before.seen()) != 0 {
		t.Fatalf("stale dispatch %v, remaining %d/%d", before.seen(), n, active)
	}
	resumed()
	waitFor(t, "winner completed", restarted.findQueue(id).Idle)
	assertCompletedHandoff(t, restarted, id, source.UserID, "review", after.seen())
}
