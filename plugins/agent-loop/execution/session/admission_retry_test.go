package session

import (
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

func TestReceiptDuringResidentLockAndIdenticalRetry(t *testing.T) {
	s, row := readySource(t)
	s.SetChatterForTest(newRestoreChat(false))
	peer := New(s.db, s.sbx, s.agents, s.repositories)
	unlock, err := s.sbx.LockRecovery(t.Context(), row.SandboxID)
	if err != nil {
		t.Fatal(err)
	}
	release := sync.OnceFunc(unlock)
	defer release()
	in := conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: "review", References: []chatref.ReferenceInput{}}
	read := func(s *Service) conversationopsapi.Receipt {
		got, err := s.MessageReceipt(t.Context(), row.ID, row.UserID, in.ClientMessageID)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	type admission struct {
		response conversationopsapi.TurnWaiting
		err      error
	}
	results := make(chan admission, 2)
	submit := func(input conversationopsapi.TurnInput) {
		response, err := s.QueueTurn(row.ID, row.UserID, input)
		results <- admission{response, err}
	}
	go submit(in)
	waitFor(t, "request registered before reference preparation", func() bool { return read(s).State == conversationopsapi.ReceiptUnknown })
	if got := read(peer); got.State != conversationopsapi.ReceiptUnknown {
		t.Fatalf("peer ended preparation prematurely: %+v", got)
	}
	// The launcher sends [] and the chat composer omits empty references.
	retry := in
	retry.References = nil
	go submit(retry)
	release()
	first, second := <-results, <-results
	if first.err != nil || second.err != nil || first.response.UserMsgID == "" || first.response.UserMsgID != second.response.UserMsgID {
		t.Fatalf("admissions: %+v %+v", first, second)
	}
	if got := read(peer); got.State != conversationopsapi.ReceiptAccepted || got.UserMsgID != first.response.UserMsgID {
		t.Fatalf("receipt: %+v", got)
	}
	waitFor(t, "one response", s.findQueue(row.ID).Idle)
	msgs, err := s.Messages(row.ID, row.UserID)
	if err != nil || len(msgs) != 2 || msgs[0].Role != messageapi.ConversationMessageRoleUser {
		t.Fatalf("unexpected transcript: %d %v", len(msgs), err)
	}
	in.ClientMessageID = uuid.NewString()
	in.Text = " "
	if _, err := s.QueueTurn(row.ID, row.UserID, in); err == nil || read(s).State != conversationopsapi.ReceiptAbsent || read(peer).State != conversationopsapi.ReceiptAbsent {
		t.Fatal("rejected submission remained in flight")
	}
}

func TestChatAdmissionRollsBackSkippedWrites(t *testing.T) {
	for _, table := range []string{"conversation_messages", "chat_receipts", "chat_pending_turns"} {
		t.Run(table, func(t *testing.T) {
			s, row := readySource(t)
			chat := newRestoreChat(false)
			s.SetChatterForTest(chat)
			if err := s.db.Exec("CREATE TRIGGER skip_write BEFORE INSERT ON " + table + " BEGIN SELECT RAISE(IGNORE); END").Error; err != nil {
				t.Fatal(err)
			}
			input := conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: "synthetic retry"}
			if _, err := s.QueueTurn(row.ID, row.UserID, input); err == nil {
				t.Fatal("acknowledged a partial admission")
			}
			for _, model := range []any{&conversationschema.ConversationMessage{}, &turnqueueschema.ChatReceipt{}, &turnqueueschema.ChatPendingTurn{}} {
				var n int64
				if err := s.db.Model(model).Where("session_id = ?", row.ID).Count(&n).Error; err != nil || n != 0 {
					t.Fatalf("partial write to %T: %d, %v", model, n, err)
				}
			}
			if len(chat.seen()) != 0 {
				t.Fatal("dispatched a rolled back turn")
			}
			if err := s.db.Exec("DROP TRIGGER skip_write").Error; err != nil {
				t.Fatal(err)
			}
			if _, err := s.QueueTurn(row.ID, row.UserID, input); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "drain retry", s.findQueue(row.ID).Idle)
			if len(chat.seen()) != 1 {
				t.Fatal("retry did not run exactly once")
			}
		})
	}
}

func TestReorderedWaiterStaysOutOfCompactHistory(t *testing.T) {
	s, row := readySource(t)
	chat := newRestoreChat(true)
	s.SetChatterForTest(chat)
	send := func(text string) string {
		t.Helper()
		ack, err := s.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: text})
		if err != nil {
			t.Fatal(err)
		}
		return ack.UserMsgID
	}
	first := send("first-marker")
	drain := sync.OnceFunc(func() {
		close(chat.release)
		waitFor(t, "reordered queue drained", s.findQueue(row.ID).Idle)
	})
	defer drain()
	waitFor(t, "one active prompt", func() bool { return len(chat.seen()) == 1 })
	last := send("later-marker")
	compact := send("/compact")
	next := send("next-marker")
	if err := s.ReorderQueued(row.ID, row.UserID, []string{compact, next, last}); err != nil {
		t.Fatal(err)
	}
	page, more, err := s.ReadMessagePage(row.ID, row.UserID, "", 10)
	if err != nil || more || len(page) != 1 || page[0].ID != first {
		t.Fatalf("waiting input on transcript page: %+v, %v", page, err)
	}
	drain()
	calls := chat.seen()
	if len(calls) != 3 || !strings.Contains(calls[1], "first-marker") || !strings.Contains(calls[1], "next-marker") ||
		strings.Contains(calls[1], "later-marker") || calls[2] != "later-marker" {
		t.Fatalf("unexpected context after reorder: %q", calls)
	}
	msgs, err := s.Messages(row.ID, row.UserID)
	if err != nil || len(msgs) != 7 || msgs[1].TurnID != first || msgs[2].ID != compact ||
		msgs[2].Status != messageapi.ConversationMessageStatusContextCompact || msgs[3].ID != next || msgs[5].ID != last {
		t.Fatalf("transcript out of execution order: %+v, %v", msgs, err)
	}
}
