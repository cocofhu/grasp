package session

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
)

// askChat raises a question and a form the way the ask_question / ask_form
// tools do while the turn runs.
type askChat struct {
	host      *mcp.Host
	sessionID string
}

func (c *askChat) ChatWithTimeout(_ context.Context, _ uint, _ string, _ []models.PromptImage, _ time.Duration, _ *models.ChatExecution, onEvent func(json.RawMessage)) (*models.TokenUsage, models.TokenUsageByModel, error) {
	c.host.SetPendingQuestions(c.sessionID, []models.ReactQuestion{{ID: "q1", Prompt: "Which database?", Options: []models.ReactOption{{ID: "pg", Label: "Postgres", Recommended: true}, {ID: "my", Label: "MySQL"}}}})
	c.host.SetPendingForms(c.sessionID, []models.ReactForm{{Fields: []models.ReactFormField{{Name: "url", Label: "URL"}}}})
	onEvent(json.RawMessage(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Pick one"}}`))
	return nil, nil, nil
}

func (*askChat) Cancel(uint) {}

func TestConversationReplyKeepsQuestionsRaisedThisTurn(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	conversation, _, _, _, host := newConversationFixtureWithHost(t, port, 3)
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
		return v.Status == models.ConversationStatusRunning && sessionID != ""
	})
	// Left over from an earlier turn that never finished; must not resurface.
	host.SetPendingQuestions(sessionID, []models.ReactQuestion{{ID: "stale", Prompt: "Stale?"}})
	host.SetPendingForms("other-run", []models.ReactForm{{Fields: []models.ReactFormField{{Name: "unrelated"}}}})
	conversation.SetChatterForTest(&askChat{host: host, sessionID: sessionID})
	if _, err := conversation.SendWithReferences(view.ID, "alice", "set up storage", nil, nil); err != nil {
		t.Fatal(err)
	}
	var reply conversationschema.ConversationMessage
	waitFor(t, "persisted reply", func() bool {
		messages, _ := conversation.Messages(view.ID, "alice")
		for _, m := range messages {
			if m.Role == "assistant" {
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
	if left := host.TakePendingQuestions(sessionID); len(left) != 0 {
		t.Fatalf("pending questions left after the turn: %+v", left)
	}
	if left := host.TakePendingForms(sessionID); len(left) != 0 {
		t.Fatalf("pending forms left after the turn: %+v", left)
	}
	if other := host.TakePendingForms("other-run"); len(other) != 1 || other[0].Fields[0].Name != "unrelated" {
		t.Fatalf("another session's pending forms changed: %+v", other)
	}
}
