package session

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/chatcmd"
	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
	conversationrecords "github.com/cocofhu/grasp/internal/conversation/api/storage"
	conversationopsapi "github.com/cocofhu/grasp/internal/conversationops/api"
	"github.com/cocofhu/grasp/internal/models"
)

func TestConversationCommandValidation(t *testing.T) {
	conversation := &Service{}
	for _, tc := range []struct {
		turn  conversationTurn
		code  apperr.Code
		cause error
	}{
		{conversationTurn{Text: "/skill"}, "skill_required", chatcmd.ErrSkillRequired},
		{conversationTurn{Text: "/skill ../private"}, "skill_not_found", nil},
		{conversationTurn{Text: "/new", Images: []models.PromptImage{{Name: "draft"}}}, "command_has_attachments", chatcmd.ErrAttachments},
		{conversationTurn{Text: "/new", PreviewShared: true}, "command_context_shared", chatcmd.ErrSharedContext},
	} {
		var rejection *ConversationError
		err := conversation.prepareConversationCommand("agent", &tc.turn, false)
		if !errors.As(err, &rejection) || rejection.Code != tc.code {
			t.Fatalf("%q: expected %s, got %v", tc.turn.Text, tc.code, err)
		}
		if tc.cause != nil && !errors.Is(err, tc.cause) {
			t.Fatalf("%q: expected cause %v, got %v", tc.turn.Text, tc.cause, err)
		}
	}
}

type pausedCommandStore struct {
	conversationrecords.Records
	entered, resume chan struct{}
}

func (s *pausedCommandStore) WriteContextChange(ctx context.Context, id string, change conversationapi.ContextChange, started time.Time) error {
	close(s.entered)
	<-s.resume
	return s.Records.WriteContextChange(ctx, id, change, started)
}

func TestContextCommandCannotFollowSessionRestart(t *testing.T) {
	for _, cmd := range []string{chatcmd.New, chatcmd.Compact} {
		t.Run(cmd, func(t *testing.T) {
			s, row := readySource(t)
			old, _ := newSiblingController(t, s)
			gate := &pausedCommandStore{old.Records, make(chan struct{}), make(chan struct{})}
			old.Records = gate
			release := sync.OnceFunc(func() { close(gate.resume) })
			defer release()
			input := conversationopsapi.TurnInput{Text: "/" + cmd}
			ack, err := old.QueueTurn(row.ID, row.UserID, input)
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-gate.entered:
			case <-time.After(5 * time.Second):
				t.Fatal("command never reached storage")
			}
			before := restartDuringCommand(t, s, row)
			release()
			waitFor(t, "old command retired", old.findQueue(row.ID).Idle)
			after, err := s.Load(row.ID)
			if err != nil || before.ContextID != after.ContextID || before.ContextResetPending != after.ContextResetPending {
				t.Fatal("old command changed the restarted chat", err)
			}
			states, err := s.TurnStates(t.Context(), row.ID, row.UserID, []string{ack.UserMsgID})
			if err != nil || states[ack.UserMsgID] != conversationapi.TurnAbsent {
				t.Fatalf("old command left a transcript entry: %v, %v", states, err)
			}
			if _, err := s.QueueTurn(row.ID, row.UserID, input); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "new command applied", s.findQueue(row.ID).Idle)
			if fresh, err := s.Load(row.ID); err != nil || fresh.ContextResetPending != cmd {
				t.Fatal("current worker could not change context", err)
			}
		})
	}
}

func restartDuringCommand(t *testing.T, s *Service, row *conversationapi.Session) *conversationapi.Session {
	t.Helper()
	if _, err := s.Close(t.Context(), row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Restart(t.Context(), row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	reopened, err := s.Load(row.ID)
	if err != nil || reopened.ChatID == row.ChatID {
		t.Fatal("chat did not restart", err)
	}
	return reopened
}
