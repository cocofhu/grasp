package session

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/google/uuid"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

func TestPreviewPicksInPendingPayloadAndMessage(t *testing.T) {
	s, db, id, _ := blockedConversationForQueueEdit(t)
	for _, tc := range []struct {
		name, annotations string
		want              []messageapi.ReactAnnotation
	}{
		{"old fields only", `[{"jsonPath":"title","note":"remove","quote":"Title","truncated":true}]`, nil},
		{"old and new", `[{"jsonPath":"title"},{"jsonPath":"title","selector":" #title ","url":"/docs","label":"Title","note":"remove","quote":"old","truncated":true,"tagName":"h1","text":"  Title ","outerHTML":"<h1>Title</h1>"}]`,
			[]messageapi.ReactAnnotation{{Selector: "#title", URL: "/docs", Label: "Title", TagName: "h1", Text: "Title", OuterHTML: "<h1>Title</h1>"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var input conversationopsapi.TurnInput
			if err := json.Unmarshal([]byte(`{"annotations":`+tc.annotations+`}`), &input); err != nil {
				t.Fatal(err)
			}
			input.ClientMessageID = uuid.NewString()
			if len(tc.want) == 0 {
				if _, err := s.QueueTurn(id, "alice", input); err == nil {
					t.Fatal("retired fields alone must not count as message content")
				}
			}
			input.Text = "check this"
			ack, err := s.QueueTurn(id, "alice", input)
			if err != nil {
				t.Fatal(err)
			}
			// An older controller must recognize this receipt during a rolling update.
			legacy := json.RawMessage(`{"clientMessageId":"` + input.ClientMessageID + `","text":"check this","annotations":` + tc.annotations + `,"steer":false}`)
			digest, err := conversationops.ContentDigest(legacy)
			if err != nil {
				t.Fatal(err)
			}
			if original, err := s.runtime.PendingStore().Receipt(t.Context(), id, input.ClientMessageID, digest); err != nil || original != ack.UserMsgID {
				t.Fatalf("receipt with pre-cleanup digest = %q, %v, want %q", original, err, ack.UserMsgID)
			}
			pending := pendingPreviewAnnotations(t, s, id, ack.UserMsgID)
			var saved conversationschema.ConversationMessage
			if err := db.First(&saved, "id = ?", ack.UserMsgID).Error; err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(pending, tc.want) || !slices.Equal(saved.Annotations, tc.want) {
				t.Fatalf("pending annotations = %+v, saved = %+v, want %+v", pending, saved.Annotations, tc.want)
			}
		})
	}
}

func pendingPreviewAnnotations(t *testing.T, s *Service, sessionID, messageID string) []messageapi.ReactAnnotation {
	t.Helper()
	rows, err := s.runtime.PendingStore().ReadQueue(t.Context(), sessionID, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) < 2 {
		t.Fatalf("expected a blocked turn and a queued message, got %d rows", len(rows))
	}
	last := rows[len(rows)-1]
	if last.ID != messageID {
		t.Fatalf("last queued message = %q, want %q", last.ID, messageID)
	}
	var pending conversationTurn
	if err := json.Unmarshal(last.Payload, &pending); err != nil {
		t.Fatal(err)
	}
	return pending.Annotations
}

func TestProjectChatReceiptUsesSenderAndOriginalPreviewInput(t *testing.T) {
	s, _, row := sharedChatFixture(t)
	s.SetChatterForTest(newRestoreChat(false))
	input := conversationopsapi.TurnInput{
		ClientMessageID: uuid.NewString(), Text: "review",
		Annotations: []messageapi.ReactAnnotation{{Selector: " #title ", Note: "old"}},
	}
	ack, err := s.QueueTurn(row.ID, "bob", input)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "project turn completed", s.findQueue(row.ID).Idle)

	peer, _ := newSiblingController(t, s)
	saved, _, err := peer.ReadMessagePage(row.ID, row.UserID, "", 10)
	want := []messageapi.ReactAnnotation{{Selector: "#title"}}
	if err != nil || len(saved) == 0 || saved[0].Sender != "bob" || !slices.Equal(saved[0].Annotations, want) {
		t.Fatalf("saved project message: %+v, %v", saved, err)
	}
	retry, replay, err := peer.admitTurn(row.ID, "bob", input)
	if err != nil || !replay || retry.UserMsgID != ack.UserMsgID {
		t.Fatalf("retry = %q, replay %v, %v, want %q", retry.UserMsgID, replay, err, ack.UserMsgID)
	}
	_, err = peer.QueueTurn(row.ID, "alice", input)
	requireConversationConflict(t, err, apperr.RequestConflict)

	// Both requests normalize to the same DOM pick but identify different input.
	input.Annotations[0].Note = "changed"
	_, err = peer.QueueTurn(row.ID, "bob", input)
	requireConversationConflict(t, err, apperr.RequestConflict)
}
