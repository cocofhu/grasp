package session

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/agent-loop/chatcmd"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
)

type titledChat struct {
	started chan struct{}
	resume  chan struct{}
	titles  []string
}

func (c titledChat) Cancel(uint) {}
func (c titledChat) ChatWithTimeout(ctx context.Context, _ uint, _ string, _ []blob.PromptImage, _ time.Duration, _ *messageapi.ChatExecution, emit func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
	if c.started != nil {
		close(c.started)
		select {
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		case <-c.resume:
		}
	}
	for _, title := range c.titles {
		raw, err := json.Marshal(map[string]any{"op": "event", "data": map[string]any{"type": "session_update", "update": map[string]string{"sessionUpdate": "session_info_update", "title": title}}})
		if err != nil {
			return nil, nil, err
		}
		emit(raw)
	}
	emit(json.RawMessage(`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"done"}}}}`))
	return &tokens.TokenUsage{}, nil, nil
}

func TestNativeConversationTitle(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	svc, _, _, _ := newConversationFixture(t, port, 3)
	v, err := svc.Create(t.Context(), "alice", conversationopsapi.CreateInput{ProjectID: testProject(t, svc, nil), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "sandbox ready", func() bool {
		row, err := svc.Require(v.ID, "alice")
		return err == nil && row.Status == sessionstate.Running
	})
	chat := titledChat{started: make(chan struct{}), resume: make(chan struct{}), titles: []string{"Check CI。", "Review the build", "Later name", "New Chat"}}
	svc.SetChatterForTest(chat)
	if _, err := svc.SendWithReferences(v.ID, "alice", "Check CI。Then fix it.", nil, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-chat.started:
	case <-time.After(10 * time.Second):
		t.Fatal("prompt was not dispatched")
	}
	row, err := svc.Require(v.ID, "alice")
	close(chat.resume)
	if err != nil || row.Title != "Check CI。" {
		t.Fatalf("provisional title: %+v %v", row, err)
	}
	waitFor(t, "native title", func() bool {
		row, err := svc.Require(v.ID, "alice")
		return err == nil && row.Title == "Review the build"
	})
}

func TestSideTitleDiscoveryAndRefresh(t *testing.T) {
	svc, main := readySource(t)
	id := newDeletionSide(t, svc, main)
	events, stop, err := svc.Subscribe(main.ID, main.UserID, -1, "")
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	send := func(text string, titles ...string) {
		t.Helper()
		svc.SetChatterForTest(titledChat{titles: titles})
		if _, err := svc.SendWithReferences(id, main.UserID, text, nil, nil); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "side chat settled", svc.findQueue(id).Idle)
	}
	check := func(wantUI, wantTool string) {
		t.Helper()
		row, err := svc.Require(id, main.UserID)
		if err != nil || row.Title != wantUI {
			t.Fatalf("session: %+v, %v", row, err)
		}
		group, err := svc.ChatGroup(t.Context(), main.ID)
		if err != nil || len(group) != 2 || group[1].Title != wantTool {
			t.Fatalf("discovery: %+v, %v", group, err)
		}
		if got := (sessionAccess{source: main, rows: group}).creationTitle(row, ""); got != wantTool {
			t.Fatalf("create_session replay: %q, want %q", got, wantTool)
		}
	}
	initial, err := svc.Require(id, main.UserID)
	if err != nil {
		t.Fatal(err)
	}
	check(initial.Title, main.AgentName)
	const first = "Demo internal project。"
	send("Demo  internal project。Next item", first)
	waitTitleRefresh(t, events)
	check(first, main.AgentName)
	send("Continue", first)
	check(first, main.AgentName)
	send("Follow up", first, "New Chat", "Build review", "Other")
	waitTitleRefresh(t, events)
	check("Build review", "Build review")
	manual := "Release notes"
	if _, err := svc.PatchSession(t.Context(), id, main.UserID, conversationapi.SessionPatch{Title: &manual}); err != nil {
		t.Fatal(err)
	}
	waitTitleRefresh(t, events)
	check(manual, manual)
}

func waitTitleRefresh(t *testing.T, events <-chan turnqueue.Event) {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case e, ok := <-events:
			if !ok {
				t.Fatal("subscription closed")
			}
			if e.Event == string(ConversationEventWorkspaceChanged) {
				if len(e.Payload) != 0 {
					t.Fatalf("unexpected side chat details: %+v", e.Payload)
				}
				return
			}
		case <-timeout:
			t.Fatal("parent did not receive a workspace refresh")
		}
	}
}

func TestSkillTitleUsesOnlyPrompt(t *testing.T) {
	for raw, want := range map[string]string{"/skill review Check the PR": "Check the PR", "/skill review": "", "Plain text": "Plain text"} {
		u := userInput(&conversationTurn{Text: raw, Command: chatcmd.Parse(raw)})
		if u.Text != raw || u.TitleText() != want {
			t.Fatalf("history %q, title text %q", u.Text, u.TitleText())
		}
	}
}
