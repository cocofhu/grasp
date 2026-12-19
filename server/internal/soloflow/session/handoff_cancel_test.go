package session

import (
	"errors"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solo/api"
)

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

func startBlockedHandoff(t *testing.T, s *SoloService, source *models.SoloSession) string {
	t.Helper()
	setGrants(t, s, "agent_handoff")
	var blocked atomic.Bool
	if err := s.db.Callback().Create().Before("gorm:create").Register("test:block-dispatch", func(tx *gorm.DB) {
		rows, ok := tx.Statement.Dest.(*[]models.ChatPendingTurn)
		if ok && len(*rows) > 0 && (*rows)[0].Started {
			blocked.Store(true)
			_ = tx.AddError(errors.New("cannot mark turn started"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"agentName": source.AgentName, "prompt": "review"}
	id := runWorkspaceTool(t, s, source, "agent_handoff", args).TargetSessionID
	queue := s.findQueue(id)
	if queue == nil {
		t.Fatal("handoff did not start a queue")
	}
	t.Cleanup(func() {
		queue.Cancel(true)
		waitFor(t, "handoff cleanup", queue.Idle)
	})
	waitFor(t, "blocked handoff dispatch", blocked.Load)
	return id
}

func checkHandoffCancellation(t *testing.T, remove, failUpdate bool) {
	t.Helper()
	s, source := readySource(t)
	chat := newRestoreChat(false)
	s.SetChatterForTest(chat)
	var failStatus atomic.Bool
	defer failStatus.Store(false)
	if err := s.db.Callback().Update().Before("gorm:update").Register("test:fail-stop", func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Name == "SoloMessage" && failStatus.Swap(false) {
			_ = tx.AddError(errors.New("cannot mark message stopped"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	id := startBlockedHandoff(t, s, source)
	rows, err := s.Messages(id, source.UserID)
	if err != nil || len(rows) != 1 || rows[0].Role != models.SoloMessageRoleUser {
		t.Fatalf("expected one queued user message: %+v, %v", rows, err)
	}
	turnID := rows[0].ID
	check := func(want api.TurnState, pending int) {
		t.Helper()
		states, err := s.TurnStates(t.Context(), id, source.UserID, []string{turnID})
		total, started := pendingTurnCount(t, s, id)
		if err != nil || states[turnID] != want || total != pending || started != 0 || len(chat.seen()) != 0 {
			t.Fatalf("want %s, got %v, %v, pending=%d started=%d calls=%v", want, states, err, total, started, chat.seen())
		}
	}
	check(api.TurnQueued, 1)
	if failUpdate {
		failStatus.Store(true)
		if err := s.Cancel(id, source.UserID); err == nil || failStatus.Load() {
			t.Fatalf("status write failure not reported: %v", err)
		}
		check(api.TurnQueued, 1)
	}
	if remove {
		err = s.RemoveQueued(id, source.UserID, turnID)
	} else {
		err = s.Cancel(id, source.UserID)
	}
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "cancelled handoff idle", s.findQueue(id).Idle)
	check(api.TurnStopped, 0)
}
