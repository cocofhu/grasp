package session

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	conversationmsg "github.com/cocofhu/grasp/plugins/conversation/messages"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

// Expire the execution without changing the FIFO. The blocked goroutine
// can subsequently try to commit stale output under its original token.
func leaveAbandonedHead(t *testing.T, s *Service, id string) {
	t.Helper()
	store := s.runtime.PendingStore()
	rows, err := store.ReadQueue(t.Context(), id, true)
	if err != nil || len(rows) == 0 || !rows[0].Started {
		t.Fatalf("missing active head: %d %v", len(rows), err)
	}
	var head conversationTurn
	if err := json.Unmarshal(rows[0].Payload, &head); err != nil {
		t.Fatal(err)
	}
	// Synthetic fixtures may not yet have gone through the worker.
	if head.Claim == "" {
		head.Claim = uuid.NewString()
		rows[0].Payload, err = json.Marshal(head)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Save(id, rows); err != nil {
			t.Fatal(err)
		}
	}
	result := s.db.Model(&turnqueueschema.ChatExecution{}).Where("session_id = ? AND claim IS NOT NULL", id).UpdateColumn("expires_at", 0)
	if result.Error != nil || result.RowsAffected != 1 {
		t.Fatalf("expire active execution: %v (%d rows)", result.Error, result.RowsAffected)
	}
}

func pendingTurnCount(t *testing.T, conversation *Service, id string) (total int, started int) {
	t.Helper()
	sessions, _, err := conversation.runtime.PendingStore().Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, turn := range sessions[id] {
		total++
		if turn.Started {
			started++
		}
	}
	return total, started
}

func TestConversationQueuedTurnsSurviveRestart(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	conversation, sbx, gateway, db := newConversationFixture(t, port, 3)
	insertConversationModelConfig(t, db)
	view, err := conversation.Create(context.Background(), "alice", conversationopsapi.CreateInput{ProjectID: testProject(t, conversation, nil), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	id := view.ID
	waitFor(t, "running sandbox", func() bool {
		row, err := conversation.Require(id, "alice")
		return err == nil && row.Status == sessionstate.Running
	})
	before := newRestoreChat(true)
	conversation.SetChatterForTest(before)
	if _, err := conversation.SendWithReferences(id, "alice", "first", nil, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-before.started:
	case <-time.After(5 * time.Second):
		t.Fatal("first turn did not start")
	}
	for _, text := range []string{"second", "third"} {
		if _, err := conversation.SendWithReferences(id, "alice", text, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	if total, started := pendingTurnCount(t, conversation, id); total != 3 || started != 1 {
		t.Fatalf("stored turns = %d (started %d), want 3 with the active one started", total, started)
	}

	leaveAbandonedHead(t, conversation, id)
	// A new service on the same database stands in for the next process.
	restarted := New(db, sbx, conversation.agents, conversation.repositories)
	restarted.SetProjects(conversation.projects, sbx)
	after := newRestoreChat(false)
	restarted.SetChatterForTest(after)
	if _, err := restarted.SendWithReferences(id, "alice", "must not overwrite saved queue", nil, nil); err == nil {
		t.Fatal("new messages must not overwrite a queue awaiting startup restore")
	}
	session, err := restarted.Require(id, "alice")
	if err != nil {
		t.Fatal(err)
	}
	resident, err := sbx.Get(session.SandboxID)
	if err != nil {
		t.Fatal(err)
	}
	gateway.SetStatus(resident.Name, "stopped")
	sbx.ReconcileOnStartup(context.Background())
	gateway.FailStart = true
	sbx.RecoverProjectSandboxes(context.Background())
	restarted.RestoreQueuedTurns()
	if total, _ := pendingTurnCount(t, restarted, id); total != 3 || len(after.seen()) != 0 {
		t.Fatal("queued turns must stay persisted while recovery fails")
	}
	gateway.FailStart = false
	sbx.RecoverProjectSandboxes(context.Background())

	waitFor(t, "restored turns answered", func() bool {
		msgs, _ := restarted.Messages(id, "alice")
		n := 0
		for _, m := range msgs {
			if m.Role == "assistant" && m.Status == "ok" {
				n++
			}
		}
		return n == 2
	})
	if got := after.seen(); len(got) != 2 || got[0] != "second" || got[1] != "third" {
		t.Fatalf("restored prompts = %q, want second then third", got)
	}
	msgs, _ := restarted.Messages(id, "alice")
	var order []string
	for _, m := range msgs {
		switch m.Role {
		case "user":
			order = append(order, string(m.Role)+":"+m.Content+":"+string(m.Status))
		case "assistant":
			order = append(order, string(m.Role)+":"+string(m.Status)+":"+m.Error)
		}
	}
	want := []string{
		"user:first:stopped", "assistant:stopped:" + prompts.Text(lang.EN, conversationmsg.StatusRestartStopped, nil),
		"user:second:", "assistant:ok:", "user:third:", "assistant:ok:",
	}
	if strings.Join(order, "|") != strings.Join(want, "|") {
		t.Fatalf("transcript = %q\nwant %q", order, want)
	}
	waitFor(t, "stored turns cleared", func() bool {
		total, _ := pendingTurnCount(t, restarted, id)
		return total == 0
	})

	// The old process's turn is still blocked; settle it like a process exit.
	if c := conversation.lookup(id); c != nil {
		c.sess.Cancel(true)
	}
}

func TestConversationRestoreRunsATurnThatNeverReachedTheTranscript(t *testing.T) {
	conversation, _, _, db := newConversationFixture(t, 0, 3)
	row := conversationschema.Conversation{ID: "conversation-restore-1", UserID: "alice", AgentName: "agentA", Status: sessionstate.Running}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(&conversationTurn{ID: "turn-unwritten", Text: "never written"})
	if err := conversation.runtime.PendingStore().Save(row.ID, []turnqueue.PendingTurn{{ID: "turn-unwritten", Started: true, Payload: payload}}); err != nil {
		t.Fatal(err)
	}
	leaveAbandonedHead(t, conversation, row.ID)
	// Lose one ordinary queue read at each startup stage.
	var failNext atomic.Bool
	failNext.Store(true)
	if err := db.Callback().Query().Before("gorm:query").Register("interrupt-pending-read", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Dest.(*[]turnqueueschema.ChatPendingTurn); ok && failNext.Swap(false) {
			_ = tx.AddError(errors.New("pending queue unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	conversation = New(db, conversation.sbx, conversation.agents, conversation.repositories)
	if failNext.Swap(true) {
		t.Fatal("missing initial scan")
	}
	chat := newRestoreChat(true)
	conversation.SetChatterForTest(chat)
	conversation.RestoreQueuedTurns()
	c := conversation.lookup(row.ID)
	if c == nil || failNext.Load() {
		t.Fatal("restore failed to reopen the session after a transient read error")
	}
	defer c.sess.Cancel(true)
	waitFor(t, "unwritten turn runs", func() bool {
		var user conversationschema.ConversationMessage
		return db.First(&user, "id = ?", "turn-unwritten").Error == nil && user.Content == "never written"
	})
}

func TestConversationRestoreDropsTurnsOfEndedSessions(t *testing.T) {
	conversation, _, _, db := newConversationFixture(t, 0, 3)
	for _, s := range []conversationschema.Conversation{
		{ID: "conversation-closed", UserID: "alice", AgentName: "agentA", Status: sessionstate.Closed},
		{ID: "conversation-error", UserID: "alice", AgentName: "agentA", Status: sessionstate.Error},
	} {
		if err := db.Create(&s).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"conversation-closed", "conversation-error", "conversation-deleted"} {
		payload, _ := json.Marshal(&conversationTurn{ID: id + "-q", Text: "queued"})
		if err := conversation.runtime.PendingStore().Save(id, []turnqueue.PendingTurn{{ID: id + "-q", Payload: payload}}); err != nil {
			t.Fatal(err)
		}
	}
	conversation = New(db, conversation.sbx, conversation.agents, conversation.repositories)
	conversation.SetChatterForTest(newRestoreChat(false))
	conversation.RestoreQueuedTurns()
	for _, id := range []string{"conversation-closed", "conversation-error", "conversation-deleted"} {
		if conversation.lookup(id) != nil {
			t.Fatalf("%s: an ended session must not be reopened", id)
		}
		if total, _ := pendingTurnCount(t, conversation, id); total != 0 {
			t.Fatalf("%s: stored turns left = %d", id, total)
		}
	}
}

func TestConversationStartupRestoreDoesNotInterruptNewTurns(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	conversation, _, _, db := newConversationFixture(t, port, 3)
	insertConversationModelConfig(t, db)
	view, err := conversation.Create(context.Background(), "alice", conversationopsapi.CreateInput{ProjectID: testProject(t, conversation, nil), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "running sandbox", func() bool {
		row, err := conversation.Require(view.ID, "alice")
		return err == nil && row.Status == sessionstate.Running
	})
	chat := newRestoreChat(true)
	conversation.SetChatterForTest(chat)
	if _, err := conversation.SendWithReferences(view.ID, "alice", "new after startup", nil, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-chat.started:
	case <-time.After(5 * time.Second):
		t.Fatal("new turn did not start")
	}
	conversation.RestoreQueuedTurns()
	messages, err := conversation.Messages(view.ID, "alice")
	if err != nil {
		t.Fatal(err)
	}
	for _, message := range messages {
		if message.Role == "user" && message.Status == "stopped" || message.Role == "assistant" && message.Error == prompts.Text(lang.EN, conversationmsg.StatusRestartStopped, nil) {
			t.Fatal("startup restore interrupted a turn accepted by the new process")
		}
	}
	if c := conversation.lookup(view.ID); c != nil {
		c.sess.Cancel(true)
	}
}

func TestConversationFinishedBetweenStartupScans(t *testing.T) {
	owner, row := readySource(t)
	first := newRestoreChat(true)
	release := sync.OnceFunc(func() { close(first.release) })
	defer release()
	owner.SetChatterForTest(first)
	if _, err := owner.SendWithReferences(row.ID, row.UserID, "first", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first turn started", func() bool { return len(first.seen()) == 1 })
	next := New(owner.db, owner.sbx, owner.agents, owner.repositories)
	next.SetProjects(owner.projects, owner.env)
	chat := newRestoreChat(false)
	next.SetChatterForTest(chat)
	if !next.runtime.Deferred(row.ID) {
		t.Fatal("startup scan missed active turn")
	}
	release()
	waitFor(t, "owner finished", owner.findQueue(row.ID).Idle)
	next.RestoreQueuedTurns()
	if next.runtime.ConversationRecoveryPending(row.ID) {
		t.Fatal("finished queue still gates admission")
	}
	if _, err := next.SendWithReferences(row.ID, row.UserID, "second", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "new turn finished", next.findQueue(row.ID).Idle)
	if got := chat.seen(); len(got) != 1 || !strings.Contains(got[0], "second") {
		t.Fatalf("unexpected dispatch: %v", got)
	}
}
