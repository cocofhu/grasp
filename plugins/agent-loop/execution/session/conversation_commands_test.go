package session

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/agent-loop/chatcmd"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationrecords "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/transcript"
	"github.com/cocofhu/grasp/plugins/storage/blob"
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
		{conversationTurn{Text: "/new", Images: []blob.PromptImage{{Name: "draft"}}}, "command_has_attachments", chatcmd.ErrAttachments},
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

type pausedPreamble struct {
	conversationrecords.Records
	entered, resume chan struct{}
}

func (p *pausedPreamble) HistoryPreamble(context.Context, string, string, string, int) (transcript.Preamble, error) {
	close(p.entered)
	<-p.resume
	return transcript.Preamble{}, context.DeadlineExceeded
}

func TestExpiredWorkerCannotFailUndispatchedInput(t *testing.T) {
	owner, row := readySource(t)
	owner.SetChatterForTest(newRestoreChat(false))
	send := func(text string) {
		t.Helper()
		if _, err := owner.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{Text: text, ClientMessageID: uuid.NewString()}); err != nil {
			t.Fatal(err)
		}
	}
	for _, text := range []string{"first", "/compact"} {
		send(text)
		waitFor(t, "queue drained", owner.findQueue(row.ID).Idle)
	}
	peer, _ := newSiblingController(t, owner)
	chat := newRestoreChat(false)
	peer.SetChatterForTest(chat)
	gate := &pausedPreamble{owner.Records, make(chan struct{}), make(chan struct{})}
	owner.Records = gate
	release := sync.OnceFunc(func() { close(gate.resume) })
	defer release()
	send("pending")
	select {
	case <-gate.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("preamble was never requested")
	}
	leaveAbandonedHead(t, owner, row.ID)
	release()
	waitFor(t, "expired worker exits", owner.findQueue(row.ID).Idle)
	peer.RestoreQueuedTurns()
	waitFor(t, "peer dispatches input", func() bool { return len(chat.seen()) > 0 && peer.findQueue(row.ID).Idle() })
	if got := chat.seen(); len(got) != 1 || !strings.Contains(got[0], "pending") {
		t.Fatalf("dispatched prompts %q", got)
	}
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
			input := conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: "/" + cmd}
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
			if cmd == chatcmd.Compact {
				// A fresh, empty context skips compaction. Give the current
				// owner actual history before exercising its reset.
				s.SetChatterForTest(newRestoreChat(false))
				if _, err := s.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: "after restart"}); err != nil {
					t.Fatal(err)
				}
				waitFor(t, "history recorded", s.findQueue(row.ID).Idle)
			}
			input.ClientMessageID = uuid.NewString()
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

func TestRestartRestoresOnlyCurrentContextOnce(t *testing.T) {
	for _, tc := range []struct {
		name, command, pending string
		history                bool
	}{
		{"empty", "", "", false},
		{"ordinary", "", messageapi.ContextRestore, true},
		{"after new", "/new", messageapi.ContextRestore, true},
		{"pending new", "/new", chatcmd.New, false},
		{"pending compact", "/compact", chatcmd.Compact, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, row := readySource(t)
			s.SetChatterForTest(newRestoreChat(false))
			send := func(text string) {
				t.Helper()
				if _, err := s.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: text}); err != nil {
					t.Fatal(err)
				}
				waitFor(t, "queue drained", s.findQueue(row.ID).Idle)
			}
			if tc.command != "" {
				send("discarded-marker")
				send(tc.command)
			}
			if tc.history {
				send("package orbitZ99")
			}
			reopened := restartDuringCommand(t, s, row)
			if reopened.ContextResetPending != tc.pending || reopened.ContextResetTurnID != "" {
				t.Fatalf("reset after restart = %q owner=%q", reopened.ContextResetPending, reopened.ContextResetTurnID)
			}
			next := newRestoreChat(false)
			s.SetChatterForTest(next)
			send("continue")
			send("follow-up")
			got := next.seen()
			if len(got) != 2 || got[1] != "follow-up" || !strings.Contains(got[0], "continue") ||
				strings.Contains(got[0], "package orbitZ99") != tc.history ||
				strings.Contains(got[0], "discarded-marker") != (tc.command == "/compact") {
				t.Fatalf("unexpected context: %q", got)
			}
			if current, err := s.Load(row.ID); err != nil || current.ContextResetPending != "" || current.ContextResetTurnID != "" {
				t.Fatal("successful prompt did not consume the reset", err)
			}
		})
	}
}

func TestCancelledRestartKeepsContextForRetry(t *testing.T) {
	s, row := readySource(t)
	submit := func(text string) {
		t.Helper()
		if _, err := s.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	s.SetChatterForTest(newRestoreChat(false))
	submit("package orbitZ99")
	waitFor(t, "initial turn", s.findQueue(row.ID).Idle)
	restartDuringCommand(t, s, row)
	blocked := newRestoreChat(true)
	defer close(blocked.release)
	s.SetChatterForTest(blocked)
	submit("continue")
	waitFor(t, "first restored prompt", func() bool { return len(blocked.seen()) == 1 })
	if err := cancelFixtureTurn(t, s, row.ID, row.UserID, fixtureTurnID(t, s, row.ID)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "cancelled", s.findQueue(row.ID).Idle)
	current, err := s.Load(row.ID)
	if err != nil || current.ContextResetPending != messageapi.ContextRestore {
		t.Fatal("cancelled turn consumed the reset", err)
	}
	next := newRestoreChat(false)
	s.SetChatterForTest(next)
	submit("retry")
	waitFor(t, "retry finished", s.findQueue(row.ID).Idle)
	if got := next.seen(); len(got) != 1 || !strings.Contains(got[0], "package orbitZ99") {
		t.Fatalf("context missing on retry: %q", got)
	}
}
