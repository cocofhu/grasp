package session

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationrecords "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

// askChat raises a question and a form the way the ask_question / ask_form
// tools do while the turn runs.
type askChat struct {
	peer      *Service
	sessionID string
}

func (c *askChat) ChatWithTimeout(ctx context.Context, _ uint, _ string, _ []blob.PromptImage, _ time.Duration, _ *messageapi.ChatExecution, onEvent func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
	if err := c.peer.StoreInteraction(ctx, c.sessionID, []messageapi.ReactQuestion{{ID: "q1", Prompt: "Which database?", Options: []messageapi.ReactOption{{ID: "pg", Label: "Postgres", Recommended: true}, {ID: "my", Label: "MySQL"}}}}, nil); err != nil {
		return nil, nil, err
	}
	if err := c.peer.StoreInteraction(ctx, c.sessionID, nil, []messageapi.ReactForm{{Fields: []messageapi.ReactFormField{{Name: "url", Label: "URL"}}}}); err != nil {
		return nil, nil, err
	}
	onEvent(conversationChunk("ask", "agent_message_chunk", "Pick one"))
	return nil, nil, nil
}

func (*askChat) Cancel(uint) {}

func TestStoreInteractionRequiresReplyWriter(t *testing.T) {
	s := &Service{}
	if err := s.StoreInteraction(t.Context(), "chat", []messageapi.ReactQuestion{{ID: "q1"}}, nil); err == nil {
		t.Fatal("accepted interaction without a reply writer")
	}
}

func TestConversationReplyKeepsQuestionsRaisedThisTurn(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	conversation, _, _, _, _ := newConversationFixtureWithHost(t, port, 3)
	view, err := conversation.Create(context.Background(), "alice", conversationopsapi.CreateInput{ProjectID: testProject(t, conversation, nil), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = conversation.Close(context.Background(), view.ID, "alice") }()
	var sessionID string
	waitFor(t, "running Conversation sandbox", func() bool {
		v, err := conversation.Get(context.Background(), view.ID, "alice")
		if err != nil {
			return false
		}
		sessionID = v.ID
		return v.Status == sessionstate.Running && sessionID != ""
	})
	peer, _ := newSiblingController(t, conversation, WithFileDeliveryReplies(conversationrecords.NewFileDeliveryReplies(conversation.db)))
	if err := peer.StoreInteraction(t.Context(), sessionID, []messageapi.ReactQuestion{{ID: "stale"}}, nil); err == nil {
		t.Fatal("accepted a question outside an active turn")
	}
	conversation.SetChatterForTest(&askChat{peer: peer, sessionID: sessionID})
	if _, err := conversation.SendWithReferences(view.ID, "alice", "set up storage", nil, nil); err != nil {
		t.Fatal(err)
	}
	var reply conversationschema.ConversationMessage
	waitFor(t, "persisted reply", func() bool {
		messages, _ := conversation.Messages(view.ID, "alice")
		for _, m := range messages {
			if m.Role == "assistant" && m.Status == messageapi.ConversationMessageStatusOK {
				reply = m
				return true
			}
		}
		return false
	})
	if len(reply.Questions) != 1 || reply.Questions[0].ID != "q1" || !reply.Questions[0].Options[0].Recommended {
		t.Fatalf("questions = %+v", reply.Questions)
	}
	if len(reply.Forms) != 1 || reply.Forms[0].Fields[0].Name != "url" {
		t.Fatalf("forms = %+v", reply.Forms)
	}
	if reply.Content != "Pick one" {
		t.Fatal("tool delivery replaced the final reply")
	}
	if err := peer.StoreInteraction(t.Context(), sessionID, nil, []messageapi.ReactForm{{}}); err == nil {
		t.Fatal("accepted forms after the reply settled")
	}
}
