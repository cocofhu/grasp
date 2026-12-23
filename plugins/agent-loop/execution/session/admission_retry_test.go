package session

import (
	"sync"
	"testing"

	"github.com/google/uuid"

	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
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
