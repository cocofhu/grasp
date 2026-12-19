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

	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/models"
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
			if tc.fail && !errors.Is(reported, chatsession.ErrPendingSave) || !tc.fail && reported != nil {
				t.Fatalf("unexpected error after queue edit: %v", reported)
			}
			assertQueueAfterRestart(t, conversation, db, id, tc.want)
		})
	}
}

func assertQueueAfterRestart(t *testing.T, conversation *ConversationService, db *gorm.DB, id string, want int) {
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

func restoredQueuePrompts(t *testing.T, conversation *ConversationService, db *gorm.DB, id string) []string {
	t.Helper()
	// No later mutation in the old process can repair the snapshot.
	restarted := NewConversationService(db, conversation.sbx, conversation.agents, conversation.repositories)
	after := newRestoreChat(false)
	restarted.SetChatterForTest(after)
	restarted.RestoreQueuedTurns()
	if next := restarted.findQueue(id); next != nil {
		waitFor(t, "restored worker idle", next.Idle)
	}
	return after.seen()
}

func blockedConversationForQueueEdit(t *testing.T) (*ConversationService, *gorm.DB, string, *atomic.Bool) {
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

func newConversationForQueueEdit(t *testing.T, before conversationChatter, failSave func() bool) (*ConversationService, *gorm.DB, string) {
	t.Helper()
	acp, port := fakeACPServer(t)
	t.Cleanup(acp.Close)
	conversation, _, _, db := newConversationFixture(t, port, 3)
	insertConversationModelConfig(t, db)
	if err := db.Callback().Delete().Before("gorm:delete").Register("conversation:fail-pending-save", func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Name == "ChatPendingTurn" && failSave() {
			_ = tx.AddError(errors.New("pending store temporarily unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	view, err := conversation.Create(context.Background(), "alice", ConversationCreateInput{ProjectID: testProject(t, conversation, nil), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	id := view.ID
	waitFor(t, "sandbox ready", func() bool {
		row, err := conversation.Require(id, "alice")
		return err == nil && row.Status == models.ConversationStatusRunning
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
			old := NewConversationService(s.db, residents, s.agents, s.repositories)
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
			restoredQueuePrompts(t, old, s.db, row.ID)
			release()
			waitFor(t, "retired controller", old.findQueue(row.ID).Idle)
			messages, err := s.Messages(row.ID, row.UserID)
			if err != nil || len(messages) != 2 || messages[0].Status != models.ConversationMessageStatusStopped ||
				messages[1].Status != models.ConversationMessageStatusStopped || phase == "preparing" && len(chat.seen()) != 0 {
				t.Fatalf("retired controller dispatched or changed the result: calls=%v transcript=%+v err=%v", chat.seen(), messages, err)
			}
		})
	}
}
