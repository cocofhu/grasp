package session

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"

	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

func ids(rows []conversationapi.Message) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.ID
	}
	return out
}

func TestConversationMessagePageWalksBackByTurn(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	conversation, _, _, db := newConversationFixture(t, port, 3)
	conversation.SetChatterForTest(newGateChat(false))
	view, err := conversation.Create(context.Background(), "alice", conversationopsapi.CreateInput{ProjectID: testProject(t, conversation, nil), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = conversation.Close(context.Background(), view.ID, "alice") }()
	at := time.Date(2026, 12, 6, 2, 0, 0, 0, time.UTC)
	// u1 a1 u2 a2 u3 a3 s4: three turns and a system row.
	u, a := messageapi.ConversationMessageRoleUser, messageapi.ConversationMessageRoleAssistant
	for i, role := range []messageapi.ConversationMessageRole{u, a, u, a, u, a, messageapi.ConversationMessageRoleSystem} {
		row := conversationschema.ConversationMessage{ID: fmt.Sprintf("m%d", i), SessionID: view.ID, Role: role, Content: string(role), CreatedAt: at.Add(time.Duration(i) * time.Minute)}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}

	latest, err := conversation.MessagePage(view.ID, "alice", "", 4)
	if err != nil || !latest.HasMore || fmt.Sprint(ids(latest.Messages)) != "[m4 m5 m6]" {
		t.Fatalf("latest page = %v more=%v err=%v (a page must not open on a reply)", ids(latest.Messages), latest.HasMore, err)
	}
	older, err := conversation.MessagePage(view.ID, "alice", "m4", 4)
	if err != nil || older.HasMore || fmt.Sprint(ids(older.Messages)) != "[m0 m1 m2 m3]" {
		t.Fatalf("older page = %v more=%v err=%v", ids(older.Messages), older.HasMore, err)
	}
	all, err := conversation.MessagePage(view.ID, "alice", "", 100)
	if err != nil || all.HasMore || len(all.Messages) != 7 {
		t.Fatalf("whole history = %v more=%v err=%v", ids(all.Messages), all.HasMore, err)
	}
	tiny, err := conversation.MessagePage(view.ID, "alice", "", 0)
	if err != nil || !tiny.HasMore || fmt.Sprint(ids(tiny.Messages)) != "[m6]" {
		t.Fatalf("limit clamps to 2, then the reply moves to the older page: %v", ids(tiny.Messages))
	}
	rest, err := conversation.MessagePage(view.ID, "alice", "m6", 2)
	if err != nil || fmt.Sprint(ids(rest.Messages)) != "[m4 m5]" {
		t.Fatalf("the moved reply opens the older page with its user message: %v", ids(rest.Messages))
	}
	unknown, err := conversation.MessagePage(view.ID, "alice", "gone", 4)
	if err != nil || unknown.HasMore || len(unknown.Messages) != 0 {
		t.Fatalf("unknown cursor = %+v err=%v", unknown, err)
	}
	if _, err := conversation.MessagePage(view.ID, "mallory", "", 4); err == nil {
		t.Fatal("another user read the history")
	}
}

func TestConversationReadsPreserveSavedTimeline(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	conversation, _, _, db := newConversationFixture(t, port, 3)
	conversation.SetChatterForTest(newGateChat(false))
	view, err := conversation.Create(context.Background(), "alice", conversationopsapi.CreateInput{ProjectID: testProject(t, conversation, nil), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = conversation.Close(context.Background(), view.ID, "alice") }()
	events := []json.RawMessage{conversationChunk("g2", "agent_message_chunk", "Hel"), conversationChunk("g2", "agent_message_chunk", "lo")}
	row := conversationschema.ConversationMessage{ID: "reply:g2", SessionID: view.ID, TurnID: "g2", Role: messageapi.ConversationMessageRoleAssistant, Content: "Hello", Events: events}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	rows, err := conversation.Messages(view.ID, "alice")
	if err != nil {
		t.Fatal(err)
	}
	page, err := conversation.MessagePage(view.ID, "alice", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || len(page.Messages) != 1 || !reflect.DeepEqual(rows[0].Events, events) || !reflect.DeepEqual(page.Messages[0].Events, events) {
		t.Fatalf("saved event boundaries changed on read: rows=%+v page=%+v", rows, page)
	}
}
