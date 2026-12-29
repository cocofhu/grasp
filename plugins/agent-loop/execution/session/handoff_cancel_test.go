package session

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"

	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

// The HTTP listener accepts cancellation before the startup sweep has a worker
// to settle a handoff that was preparing its sandbox during shutdown.
func TestHandoffCancelBeforeRecovery(t *testing.T) {
	for _, tc := range []struct {
		name   string
		marker *string
		status messageapi.ConversationMessageStatus
		want   conversationapi.TurnState
	}{
		{name: "preparing", marker: new(""), want: conversationapi.TurnStopped},
		{name: "preparing with context", marker: new("context"), want: conversationapi.TurnStopped},
		{name: "dispatched", want: conversationapi.TurnRecorded},
		{name: "already failed", marker: new(""), status: messageapi.ConversationMessageStatusFailed, want: conversationapi.TurnFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			restarted, row, turnID := savedHandoffForCancel(t, tc.marker, tc.status)
			if tc.want == conversationapi.TurnStopped {
				restore := injectConversationRestoreFailure(t, restarted.db, "clear")
				err := cancelFixtureTurn(t, restarted, row.ID, row.UserID, turnID)
				restore()
				states, readErr := restarted.SavedTurnStates(t.Context(), row.ID, []string{turnID})
				if err == nil || readErr != nil || states[turnID] != conversationapi.TurnRecorded || !restarted.runtime.Deferred(row.ID) {
					t.Fatalf("failed clear did not roll back: %v, %v, %v", err, states, readErr)
				}
			}
			if tc.marker == nil {
				err := cancelFixtureTurn(t, restarted, row.ID, row.UserID, turnID)
				pending, started := pendingTurnCount(t, restarted, row.ID)
				if err == nil || pending != 1 || started != 1 || !restarted.runtime.Deferred(row.ID) {
					t.Fatalf("lost dispatch before reconnect: %v, pending=%d started=%d", err, pending, started)
				}
				return
			}
			if err := cancelFixtureTurn(t, restarted, row.ID, row.UserID, turnID); err != nil {
				t.Fatal(err)
			}
			restarted.RestoreQueuedTurns()
			states, err := restarted.TurnStates(t.Context(), row.ID, row.UserID, []string{turnID})
			pending, _ := pendingTurnCount(t, restarted, row.ID)
			if err != nil || states[turnID] != tc.want || pending != 0 || restarted.findQueue(row.ID) != nil {
				t.Fatalf("after cancel: got %v, want %v, pending=%d, err=%v", states, tc.want, pending, err)
			}
		})
	}
}

func savedHandoffForCancel(t *testing.T, marker *string, status messageapi.ConversationMessageStatus) (*Service, *conversationapi.Session, string) {
	t.Helper()
	return savedHandoffForRecovery(t, marker, status, true)
}

func savedHandoffForRecovery(t *testing.T, marker *string, status messageapi.ConversationMessageStatus, started bool) (*Service, *conversationapi.Session, string) {
	t.Helper()
	s, row := readySource(t)
	msg := conversationschema.ConversationMessage{ID: "first", SessionID: row.ID, Role: messageapi.ConversationMessageRoleUser, Content: "review", Status: status}
	if err := s.db.Create(&msg).Error; err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(&conversationTurn{ID: msg.ID, Text: msg.Content, HandoffContextID: marker})
	if err != nil {
		t.Fatal(err)
	}
	active := turnqueue.PendingTurn{ID: msg.ID, Started: started, Payload: payload}
	if err := s.runtime.PendingStore().Save(row.ID, []turnqueue.PendingTurn{active}); err != nil {
		t.Fatal(err)
	}
	if started {
		leaveAbandonedHead(t, s, row.ID)
	}

	restarted := New(s.db, s.sbx, s.agents, s.repositories)
	restarted.SetProjects(s.projects, s.env)
	return restarted, row, msg.ID
}

func TestHandoffCancelBeforeDispatch(t *testing.T) {
	for _, tc := range []struct {
		name               string
		remove, failUpdate bool
	}{
		{name: "Cancel"},
		{name: "RemoveQueued", remove: true},
		{name: "retry after status write failure", failUpdate: true},
	} {
		t.Run(tc.name, func(t *testing.T) { checkHandoffCancellation(t, tc.remove, tc.failUpdate) })
	}
}

func startBlockedHandoff(t *testing.T, s *Service, source *conversationapi.Session) (string, func()) {
	t.Helper()
	setGrants(t, s, "send_message")
	var blocked, released atomic.Bool
	if err := s.db.Callback().Update().Before("gorm:update").Register("test:block-dispatch", func(tx *gorm.DB) {
		row, ok := tx.Statement.Dest.(*turnqueueschema.ChatPendingTurn)
		if ok && row.Started && !released.Load() {
			blocked.Store(true)
			_ = tx.AddError(errors.New("cannot mark turn started"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	args := legacyTask{AgentName: source.AgentName, Prompt: "review"}
	id := seedLegacyTurn(t, s, source, args).TargetSessionID
	queue := s.findQueue(id)
	if queue == nil {
		t.Fatal("handoff did not start a queue")
	}
	t.Cleanup(func() {
		queue.Cancel(true)
		waitFor(t, "handoff cleanup", queue.Idle)
	})
	waitFor(t, "blocked handoff dispatch", blocked.Load)
	return id, func() { released.Store(true) }
}

func checkHandoffCancellation(t *testing.T, remove, failUpdate bool) {
	t.Helper()
	s, source := readySource(t)
	chat := newRestoreChat(false)
	s.SetChatterForTest(chat)
	var failStatus atomic.Bool
	defer failStatus.Store(false)
	if err := s.db.Callback().Update().Before("gorm:update").Register("test:fail-stop", func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Name == "ConversationMessage" && failStatus.Swap(false) {
			_ = tx.AddError(errors.New("cannot mark message stopped"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	id, _ := startBlockedHandoff(t, s, source)
	rows, err := s.Messages(id, source.UserID)
	if err != nil || len(rows) != 1 || rows[0].Role != messageapi.ConversationMessageRoleUser {
		t.Fatalf("expected one queued user message: %+v, %v", rows, err)
	}
	turnID := rows[0].ID
	check := func(want conversationapi.TurnState, pending int) {
		t.Helper()
		states, err := s.TurnStates(t.Context(), id, source.UserID, []string{turnID})
		total, started := pendingTurnCount(t, s, id)
		if err != nil || states[turnID] != want || total != pending || started != 0 || len(chat.seen()) != 0 {
			t.Fatalf("want %s, got %v, %v, pending=%d started=%d calls=%v", want, states, err, total, started, chat.seen())
		}
	}
	check(conversationapi.TurnQueued, 1)
	if failUpdate {
		failStatus.Store(true)
		if err := s.RemoveQueued(id, source.UserID, turnID); err == nil || failStatus.Load() {
			t.Fatalf("status write failure not reported: %v", err)
		}
		check(conversationapi.TurnQueued, 1)
	}
	if remove {
		err = s.RemoveQueued(id, source.UserID, turnID)
	} else {
		if err := cancelFixtureTurn(t, s, id, source.UserID, turnID); !isEditStatus(err, 409) {
			t.Fatalf("stopped a waiter: %v", err)
		}
		check(conversationapi.TurnQueued, 1)
		err = s.RemoveQueued(id, source.UserID, turnID)
	}
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "cancelled handoff idle", s.findQueue(id).Idle)
	check(conversationapi.TurnStopped, 0)
}

func TestStopRetriesFailedRecoveryCleanup(t *testing.T) {
	s, row, turnID := savedHandoffForCancel(t, new(""), "")
	restore := injectConversationRestoreFailure(t, s.db, "clear")
	_, err := s.Close(t.Context(), row.ID, row.UserID)
	restore()
	got, loadErr := s.Load(row.ID)
	if err == nil || loadErr != nil || got.Status != sessionstate.Closing {
		t.Fatalf("stop=%v load=%v row=%v", err, loadErr, got)
	}
	if n, _ := pendingTurnCount(t, s, row.ID); n != 1 {
		t.Fatal("lost pending turn")
	}
	if _, err = s.Close(t.Context(), row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	states, err := s.SavedTurnStates(t.Context(), row.ID, []string{turnID})
	if n, _ := pendingTurnCount(t, s, row.ID); n != 0 || err != nil || states[turnID] != conversationapi.TurnStopped {
		t.Fatalf("remaining=%d, states=%v err=%v", n, states, err)
	}
}

func TestWithdrawHandoffAfterClaimBeforeActivation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		started bool
	}{{"waiting", false}, {"preparing", true}} {
		t.Run(tc.name, func(t *testing.T) {
			s, row, id := savedHandoffForRecovery(t, new(string), messageapi.ConversationMessageStatusUnset, tc.started)
			chat := s.runtime.Acquire(row.ID)
			var executed, removed atomic.Bool
			var removeErr error
			chat.sess, chat.stream = conversationops.NewQueue(row.ID, s.runtime.PendingStore(), conversationops.QueueHooks{
				Publish: func(event string, _ map[string]any) {
					// Withdraw at the first visible queue state before the pump starts.
					if event == turnqueue.EventQueueState && removed.CompareAndSwap(false, true) {
						removeErr = s.RemoveQueued(row.ID, row.UserID, id)
					}
				},
				Execute: func(context.Context, *conversationops.Turn) (bool, error) {
					executed.Store(true)
					return false, nil
				},
			})
			s.RestoreQueuedTurns()
			waitFor(t, "withdrawn queue idle", chat.sess.Idle)
			if !removed.Load() || removeErr != nil || executed.Load() {
				t.Fatalf("withdrawal failed: %v executed=%v", removeErr, executed.Load())
			}
			n, _ := pendingTurnCount(t, s, row.ID)
			states, err := s.TurnStates(t.Context(), row.ID, row.UserID, []string{id})
			if err != nil {
				t.Fatal(err)
			}
			unfinished, err := s.UnfinishedTurnStart(row.ID, id)
			if err != nil || !unfinished.IsZero() || n != 0 || states[id] != conversationapi.TurnStopped {
				t.Fatalf("withdrawn handoff pending=%d state=%s unfinished=%v err=%v", n, states[id], unfinished, err)
			}
		})
	}
}
