package session

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
)

// deliveringChat delivers a file during the turn, as send_artifact does, and
// records the prompt it was given.
type deliveringChat struct {
	first     string
	db        *gorm.DB
	sessionID string
	mu        sync.Mutex
	prompts   []string
}

func (c *deliveringChat) ChatWithTimeout(_ context.Context, _ uint, text string, _ []blob.PromptImage, _ time.Duration, _ *messageapi.ChatExecution, onEvent func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
	c.mu.Lock()
	c.prompts = append(c.prompts, text)
	n := len(c.prompts)
	c.mu.Unlock()
	var msg conversationschema.ConversationMessage
	if err := c.db.Where("session_id = ? AND role = ?", c.sessionID, "user").Order("created_at desc, id desc").First(&msg).Error; err != nil {
		return nil, nil, err
	}
	if n == 1 {
		c.mu.Lock()
		c.first = msg.ID
		c.mu.Unlock()
	}
	return &tokens.TokenUsage{}, nil, nil
}

func (c *deliveringChat) ConversationDeliveries(_ context.Context, session, turn string) ([]attachments.Attachment, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if session != c.sessionID || turn == "" || c.first != turn {
		return nil, nil
	}
	return []attachments.Attachment{{ArtifactID: "a1", Revision: 1, Name: "report.md", Kind: "markdown", SizeBytes: 3}}, nil
}

func (c *deliveringChat) Cancel(uint) {}

func (c *deliveringChat) prompt(i int) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if i >= len(c.prompts) {
		return ""
	}
	return c.prompts[i]
}

func conversationReply(t *testing.T, db *gorm.DB, turnID string) (conversationschema.ConversationMessage, bool) {
	t.Helper()
	var reply conversationschema.ConversationMessage
	err := db.Where("id = ?", "reply:"+turnID).First(&reply).Error
	return reply, err == nil
}

// TestConversationTurnReplyKeepsDeliveredFiles locks that a file delivered while the
// Agent ran is attached to the saved reply, even with no reply text.
func TestConversationTurnReplyKeepsDeliveredFiles(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	conversation, _, _, db := newConversationFixture(t, port, 3)
	v, err := conversation.Create(context.Background(), "alice", conversationopsapi.CreateInput{ProjectID: testProject(t, conversation, nil), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "sandbox ready", func() bool {
		row, err := conversation.Require(v.ID, "alice")
		return err == nil && row.Status == sessionstate.Running
	})
	chat := &deliveringChat{db: db, sessionID: v.ID}
	conversation.SetChatterForTest(chat)
	conversation.SetDeliveries(chat)
	if _, err := conversation.SendWithReferences(v.ID, "alice", "send me the report", nil, nil); err != nil {
		t.Fatal(err)
	}
	var user conversationschema.ConversationMessage
	waitFor(t, "reply saved", func() bool {
		if db.Where("session_id = ? AND role = ?", v.ID, "user").First(&user).Error != nil {
			return false
		}
		_, ok := conversationReply(t, db, user.ID)
		return ok
	})
	reply, _ := conversationReply(t, db, user.ID)
	if reply.Status != "ok" || len(reply.Files) != 1 || reply.Files[0].Name != "report.md" || reply.Files[0].ArtifactID != "a1" {
		t.Fatalf("reply = status %q files %+v", reply.Status, reply.Files)
	}
}

func TestConversationTurnDoesNotReplayEarlierMessages(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	conversation, _, _, db := newConversationFixture(t, port, 3)
	v, err := conversation.Create(context.Background(), "alice", conversationopsapi.CreateInput{ProjectID: testProject(t, conversation, nil), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "sandbox ready", func() bool {
		row, err := conversation.Require(v.ID, "alice")
		return err == nil && row.Status == sessionstate.Running
	})
	earlier := time.Now().Add(-time.Minute)
	for _, m := range []conversationschema.ConversationMessage{
		{ID: "m-old-user", SessionID: v.ID, Role: "user", Content: "build the login page", Status: "ok", CreatedAt: earlier},
		{ID: "reply:m-old-user", TurnID: "m-old-user", SessionID: v.ID, Role: "assistant", Content: "done", Status: "ok", CreatedAt: earlier.Add(time.Second)},
	} {
		if err := db.Create(&m).Error; err != nil {
			t.Fatal(err)
		}
	}
	chat := &deliveringChat{db: db, sessionID: v.ID}
	conversation.SetChatterForTest(chat)
	if _, err := conversation.SendWithReferences(v.ID, "alice", "now add logout", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "exact prompt", func() bool { return chat.prompt(0) != "" })
	first := chat.prompt(0)
	if first != "now add logout" {
		t.Fatalf("first prompt = %q", first)
	}
	waitFor(t, "first turn idle", func() bool {
		c := conversation.lookup(v.ID)
		return c != nil && c.sess.Ready()
	})
	if _, err := conversation.SendWithReferences(v.ID, "alice", "and a footer", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "second prompt", func() bool { return chat.prompt(1) != "" })
	if got := chat.prompt(1); got != "and a footer" {
		t.Fatalf("second prompt = %q", got)
	}
}

func TestConversationTurnKeepsUserPrompt(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	conversation, _, _, db := newConversationFixture(t, port, 3)
	v, err := conversation.Create(context.Background(), "alice", conversationopsapi.CreateInput{ProjectID: testProject(t, conversation, nil), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "sandbox ready", func() bool {
		row, err := conversation.Require(v.ID, "alice")
		return err == nil && row.Status == sessionstate.Running
	})
	earlier := time.Now().Add(-time.Minute)
	for _, m := range []conversationschema.ConversationMessage{
		{ID: "m-old-user", SessionID: v.ID, Role: "user", Content: "build the login page", Status: "ok", CreatedAt: earlier},
		{ID: "reply:m-old-user", TurnID: "m-old-user", SessionID: v.ID, Role: "assistant", Content: "done", Status: "ok", CreatedAt: earlier.Add(time.Second)},
	} {
		if err := db.Create(&m).Error; err != nil {
			t.Fatal(err)
		}
	}
	chat := &deliveringChat{db: db, sessionID: v.ID}
	conversation.SetChatterForTest(chat)
	if _, err := conversation.SendWithReferences(v.ID, "alice", "now add logout", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first prompt", func() bool { return chat.prompt(0) != "" })
	first := chat.prompt(0)
	if first != "now add logout" {
		t.Fatalf("first prompt = %q", first)
	}
}

type drainingChat struct {
	entered chan struct{}
	release chan struct{}
}

func (c drainingChat) ChatWithTimeout(ctx context.Context, _ uint, _ string, _ []blob.PromptImage, _ time.Duration, _ *messageapi.ChatExecution, onEvent func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
	onEvent(conversationChunk("guest", "agent_message_chunk", "partial answer"))
	close(c.entered)
	<-c.release
	return nil, nil, ctx.Err()
}

func (drainingChat) Cancel(uint) {}

func TestPermanentDeleteWaitsForReplyWriter(t *testing.T) {
	s, row := readySource(t)
	peer, _ := newSiblingController(t, s)
	peer.RestoreQueuedTurns()
	chat := drainingChat{entered: make(chan struct{}), release: make(chan struct{})}
	done := sync.OnceFunc(func() { close(chat.release) })
	defer done()
	s.SetChatterForTest(chat)
	if _, err := s.SendWithReferences(row.ID, row.UserID, "hold", nil, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-chat.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not start")
	}
	if _, err := s.Close(t.Context(), row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(t.Context(), row.ID, row.UserID); err == nil {
		t.Fatal("deleted a transcript while its writer was still running")
	}
	ctx := t.Context()
	spaces := []string{row.SpaceID}
	if err := peer.CheckWorkspaceSessions(ctx, row.UserID, row.ProjectID, projectapi.RemovalScope{SpaceIDs: spaces}); err == nil {
		t.Error("peer preflight missed the reply writer")
	}
	for _, remove := range []bool{false, true} {
		if err := peer.RetireWorkspaceSessions(ctx, row.UserID, row.ProjectID, projectapi.RemovalScope{SpaceIDs: spaces}, remove); err == nil {
			t.Fatal("peer retired workspace with unfinished reply")
		}
	}
	if err := peer.Delete(ctx, row.ID, row.UserID); err == nil {
		t.Fatal("peer deleted unfinished reply")
	}
	closed, err := peer.Require(row.ID, row.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if err := peer.deleteSessionRows(ctx, closed); err == nil {
		t.Fatal("transaction accepted unfinished reply")
	}
	done()
	waitFor(t, "writer exit", s.findQueue(row.ID).Idle)
	msgs, err := s.Messages(row.ID, row.UserID)
	if err != nil || len(msgs) != 2 || msgs[1].Status != messageapi.ConversationMessageStatusStopped || msgs[1].Content != "partial answer" {
		t.Fatalf("lost partial reply during close: %+v %v", msgs, err)
	}
	if err := peer.CheckWorkspaceSessions(ctx, row.UserID, row.ProjectID, projectapi.RemovalScope{SpaceIDs: spaces}); err != nil {
		t.Fatal(err)
	}
	if err := peer.Delete(t.Context(), row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	var n int64
	if err := s.db.Model(&conversationschema.ConversationMessage{}).Where("session_id = ?", row.ID).Count(&n).Error; err != nil || n != 0 {
		t.Fatalf("deleted transcript returned: %v %d", err, n)
	}
}
