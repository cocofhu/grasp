package session

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
)

// TestConversationQueueEditsSurviveRestart mirrors TestConversationQueuedTurnsSurviveRestart.
// The active prompt stays blocked while the next process reads persisted state.
// Exactly one write of the pending FIFO fails, just before the old process exits.
func TestConversationQueueEditsSurviveRestart(t *testing.T) {
	for _, tc := range []struct {
		name         string
		remove, fail bool
		want         int
	}{
		{"send", false, false, 1},
		{"failed send", false, true, 0},
		{"remove", true, false, 0},
		{"failed remove", true, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conversation, db, id, failNext := blockedConversationForQueueEdit(t)
			if !tc.remove {
				failNext.Store(tc.fail)
			}
			_, reported := conversation.SendWithReferences(id, "alice", "second", nil, nil)
			q := conversation.findQueue(id)
			if tc.remove {
				if reported != nil {
					t.Fatal(reported)
				}
				items := q.Snapshot().Items
				if len(items) != 1 {
					t.Fatalf("expected one waiting turn, got %v", items)
				}
				failNext.Store(tc.fail)
				reported = conversation.RemoveQueued(id, "alice", items[0]["id"].(string))
			}
			if failNext.Load() {
				t.Fatal("write fault was not injected")
			}
			if tc.fail && !errors.Is(reported, turnqueue.ErrPendingSave) || !tc.fail && reported != nil {
				t.Fatalf("unexpected error after queue edit: %v", reported)
			}
			assertQueueAfterRestart(t, conversation, db, id, tc.want)
		})
	}
}

func assertQueueAfterRestart(t *testing.T, conversation *Service, db *gorm.DB, id string, want int) {
	t.Helper()
	total, started := pendingTurnCount(t, conversation, id)
	q := conversation.findQueue(id)
	if memory := len(q.Snapshot().Items); started != 1 || memory != want || total-started != want {
		t.Fatalf("queued in memory=%d on disk=%d active=%d, want %d queued and one active", memory, total-started, started, want)
	}
	seen := restoredQueuePrompts(t, conversation, db, id)
	if len(seen) != want || want == 1 && !strings.HasSuffix(seen[0], "second") {
		t.Fatalf("restored Agent prompts=%v, want %d second prompts", seen, want)
	}
}

func restoredQueuePrompts(t *testing.T, conversation *Service, db *gorm.DB, id string) []string {
	t.Helper()
	leaveAbandonedHead(t, conversation, id)
	// No later mutation in the old process can repair the snapshot.
	restarted := New(db, conversation.sbx, conversation.agents, conversation.repositories)
	after := newRestoreChat(false)
	restarted.SetChatterForTest(after)
	restarted.RestoreQueuedTurns()
	if next := restarted.findQueue(id); next != nil {
		waitFor(t, "restored worker idle", next.Idle)
	}
	return after.seen()
}

func blockedConversationForQueueEdit(t *testing.T) (*Service, *gorm.DB, string, *atomic.Bool) {
	t.Helper()
	var failNext atomic.Bool
	before := newRestoreChat(true)
	conversation, db, id := newConversationForQueueEdit(t, before, func() bool { return failNext.CompareAndSwap(true, false) })
	if _, err := conversation.SendWithReferences(id, "alice", "first", nil, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-before.started:
	case <-time.After(5 * time.Second):
		t.Fatal("first prompt did not start")
	}
	if total, started := pendingTurnCount(t, conversation, id); total != 1 || started != 1 {
		t.Fatal("expected first turn on disk")
	}
	return conversation, db, id, &failNext
}

func newConversationForQueueEdit(t *testing.T, before conversationChatter, failSave func() bool) (*Service, *gorm.DB, string) {
	t.Helper()
	acp, port := fakeACPServer(t)
	t.Cleanup(acp.Close)
	conversation, _, _, db := newConversationFixture(t, port, 3)
	insertConversationModelConfig(t, db)
	inject := func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Name == "ChatPendingTurn" && failSave() {
			_ = tx.AddError(errors.New("pending store temporarily unavailable"))
		}
	}
	if err := db.Callback().Create().Before("gorm:create").Register("conversation:fail-pending-insert", inject); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Update().Before("gorm:update").Register("conversation:fail-pending-update", inject); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Delete().Before("gorm:delete").Register("conversation:fail-pending-delete", inject); err != nil {
		t.Fatal(err)
	}
	view, err := conversation.Create(context.Background(), "alice", conversationopsapi.CreateInput{ProjectID: testProject(t, conversation, nil), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	id := view.ID
	waitFor(t, "sandbox ready", func() bool {
		row, err := conversation.Require(id, "alice")
		return err == nil && row.Status == sessionstate.Running
	})
	conversation.SetChatterForTest(before)
	t.Cleanup(func() {
		if c := conversation.lookup(id); c != nil {
			c.sess.Cancel(true)
			waitFor(t, "cleanup", c.sess.Idle)
		}
	})
	return conversation, db, id
}

func TestDirectTurnRetiresAfterControllerReplacement(t *testing.T) {
	for _, phase := range []string{"preparing", "dispatched"} {
		t.Run(phase, func(t *testing.T) {
			s, row := readySource(t)
			gate := &pausedHandoff{s.sbx, make(chan struct{}), make(chan struct{})}
			residents := s.sbx
			if phase == "preparing" {
				residents = gate
			}
			old := New(s.db, residents, s.agents, s.repositories)
			old.SetProjects(s.projects, s.env)
			chat := newRestoreChat(true)
			old.SetChatterForTest(chat)
			release := sync.OnceFunc(func() {
				close(gate.release)
				close(chat.release)
			})
			defer release()
			if _, err := old.SendWithReferences(row.ID, row.UserID, "first", nil, nil); err != nil {
				t.Fatal(err)
			}
			waitFor(t, phase, func() bool {
				select {
				case <-gate.entered:
					return true
				default:
					return len(chat.seen()) != 0
				}
			})
			// Only the original controller is blocked on the wake.
			after := restoredQueuePrompts(t, s, s.db, row.ID)
			release()
			waitFor(t, "retired controller", old.findQueue(row.ID).Idle)
			messages, err := s.Messages(row.ID, row.UserID)
			if err != nil || len(messages) != 2 || messages[0].ID != messages[1].TurnID {
				t.Fatalf("unexpected transcript: %+v err=%v", messages, err)
			}
			if phase == "preparing" {
				if len(chat.seen()) != 0 || len(after) != 1 || after[0] != "first" ||
					messages[1].Status != messageapi.ConversationMessageStatusOK || len(messages[1].Events) != 1 ||
					!strings.Contains(string(messages[1].Events[0]), "reply to first") {
					t.Fatalf("expected only successor to dispatch: old=%v new=%v transcript=%+v", chat.seen(), after, messages)
				}
			} else if len(chat.seen()) != 1 || len(after) != 0 || messages[0].Status != messageapi.ConversationMessageStatusStopped ||
				messages[1].Status != messageapi.ConversationMessageStatusStopped {
				t.Fatalf("dispatched turn was replayed or changed: old=%v new=%v transcript=%+v", chat.seen(), after, messages)
			}
		})
	}
}

func TestCancelledPreparationCannotRunAfterTakeover(t *testing.T) {
	s, row := readySource(t)
	gate := &handoffPreparationGate{ConversationResidents: s.sbx, release: make(chan struct{})}
	old := New(s.db, gate, s.agents, s.repositories)
	old.SetProjects(s.projects, s.env)
	agent := newRestoreChat(false)
	old.SetChatterForTest(agent)
	request := conversationopsapi.TurnInput{ClientMessageID: "cancel-preparing", Text: "do not execute"}
	receipt, err := old.QueueTurn(row.ID, row.UserID, request)
	if err != nil {
		t.Fatal(err)
	}
	release := sync.OnceFunc(func() {
		close(gate.release)
		old.findQueue(row.ID).Cancel(true)
		waitFor(t, "cancelled worker exit", old.findQueue(row.ID).Idle)
	})
	defer release()
	waitFor(t, "preparing", gate.entered.Load)
	if err := cancelFixtureTurn(t, old, row.ID, row.UserID, receipt.UserMsgID); err != nil {
		t.Fatal(err)
	}
	// The old worker still cannot write its terminal record.
	after := restoredQueuePrompts(t, s, s.db, row.ID)
	release()
	rows, err := s.Messages(row.ID, row.UserID)
	if err != nil || len(after)+len(agent.seen()) != 0 || len(rows) != 2 || rows[0].ID != receipt.UserMsgID ||
		rows[0].Status != messageapi.ConversationMessageStatusStopped || rows[1].Status != messageapi.ConversationMessageStatusStopped {
		t.Fatalf("lost cancellation: old=%v new=%v messages=%+v err=%v", agent.seen(), after, rows, err)
	}
}
