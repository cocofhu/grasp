package services

import (
	"context"
	"encoding/json"
	"errors"
	historymodule "github.com/cocofhu/grasp/internal/history"
	"slices"
	"strings"
	"testing"

	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"

	"github.com/cocofhu/grasp/internal/agentcatalog/agentcatalogtest"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/chatcmd"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

func TestSoloCommandsUseTheSameSandbox(t *testing.T) {
	sent := make(chan string, 12)
	acp, port := fakeACPServerFramesOnChat(t, func(raw []byte) {
		var message struct{ Content string }
		if err := json.Unmarshal(raw, &message); err != nil {
			t.Error(err)
		}
		sent <- message.Content
	},
		map[string]any{"type": "session_update", "update": map[string]any{
			"sessionUpdate": "agent_message_chunk",
			"content":       map[string]any{"type": "text", "text": "done"},
		}},
		map[string]any{"type": "prompt_done"},
	)
	t.Cleanup(acp.Close)
	solo, sbx, _, db := newSoloFixture(t, port, 3)
	shared := agentcatalogtest.NewShared(t.TempDir())
	if err := shared.Save(agentapi.SharedAgentConfig{Files: []agentapi.AgentFile{
		{Path: "skills/review/SKILL.md", Content: "# Review"},
		{Path: "skills/incomplete/README.md", Content: "# No skill entry"},
	}}); err != nil {
		t.Fatal(err)
	}
	sbx.SetSharedAgent(shared)
	agent, _ := solo.agents.Get("agentA")
	agent.Files = append(agent.Files, agentapi.AgentFile{Path: "skills/notes/SKILL.md", Content: "# Notes"})
	if err := soloFixtureAgentCatalog(solo).Save(agent); err != nil {
		t.Fatal(err)
	}
	view, err := solo.Create(context.Background(), "alice", SoloCreateInput{AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(view.Skills, []string{"notes", "review"}) {
		t.Fatalf("skills = %v", view.Skills)
	}
	sandboxID := view.SandboxID
	send := func(text string) {
		t.Helper()
		if _, err := solo.SendWithReferences(view.ID, "alice", text, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, text := range []string{
		"old requirement " + strings.Repeat("log ", 8000),
		"/compact",
		"continue the same task",
		"/new chat",
		"/skill review check this draft\nkeep the examples",
		"/tmp/work.txt",
	} {
		send(text)
	}
	waitFor(t, "queued Solo commands and turns", func() bool {
		c := solo.lookup(view.ID)
		state := c.sess.Snapshot()
		return !state.Busy && state.Waiting == 0
	})
	if got := len(sent); got != 4 {
		t.Fatalf("model calls = %d, want four regular turns", got)
	}
	<-sent
	compacted := <-sent
	if !strings.HasPrefix(compacted, prompts.Text(lang.ZH, prompts.SoloCompactHeader, nil)) || !strings.Contains(compacted, "old requirement") ||
		!strings.HasSuffix(compacted, "continue the same task") || len([]rune(compacted)) > 16200 {
		t.Fatalf("unexpected compacted prompt (%d runes)", len([]rune(compacted)))
	}
	skillPrompt := <-sent
	if !strings.Contains(skillPrompt, "/root/.cursor/skills/review/SKILL.md") ||
		!strings.HasSuffix(skillPrompt, "check this draft\nkeep the examples") ||
		strings.Contains(skillPrompt, "old requirement") {
		t.Fatalf("new chat skill prompt = %q", skillPrompt)
	}
	if got := <-sent; got != "/tmp/work.txt" {
		t.Fatalf("ordinary slash-leading text = %q", got)
	}
	row, err := solo.Load(view.ID)
	if err != nil || row.SandboxID != sandboxID || row.ContextResetPending != "" || row.ContextID == "" {
		t.Fatalf("Solo state = %+v, err = %v", row, err)
	}
	sbx.mu.Lock()
	bridgeSession := sbx.live[sandboxID].acp.SessionID()
	sbx.mu.Unlock()
	if bridgeSession != "sess-3" {
		t.Fatalf("native session = %q after two resets", bridgeSession)
	}
	messages, err := solo.Messages(view.ID, "alice")
	if err != nil || len(messages) != 10 || messages[2].Status != "context_compact" || messages[5].Status != "context_new" {
		t.Fatalf("expected complete transcript and context markers, got %d messages, err = %v", len(messages), err)
	}

	sandbox, err := sbx.Get(sandboxID)
	if err != nil {
		t.Fatal(err)
	}
	history := historymodule.New(db, func(string) (sandboxapi.PreviewBinding, bool) {
		return sandboxapi.PreviewBinding{ID: sandbox.ID, RunID: sandbox.RunID, ThreadID: sandbox.ThreadID, Profile: sandbox.Profile, Solo: sandbox.Purpose == models.SandboxPurposeSolo}, true
	})
	page, err := history.ReadConversationHistory(sandbox.RunID, mcp.ConversationHistoryRequest{View: "messages"})
	if err != nil || len(page.Messages) != 5 || page.Messages[0].Content != "/new chat" {
		t.Fatalf("active conversation history = %+v, err = %v", page, err)
	}
	if err := db.Model(row).Update("session_context_pending", true).Error; err != nil {
		t.Fatal(err)
	}
	send("continue after recovery")
	waitFor(t, "recovered Solo turn", func() bool { return len(sent) == 1 })
	recovered := <-sent
	if !strings.HasPrefix(recovered, prompts.Text(lang.ZH, prompts.SoloSessionResetHeader, nil)) ||
		!strings.Contains(recovered, "check this draft") || strings.Contains(recovered, "old requirement") {
		t.Fatalf("recovered prompt = %q", recovered)
	}
	waitFor(t, "Solo queue idle", func() bool { return !solo.lookup(view.ID).sess.Snapshot().Busy })
}

func TestSoloCommandValidation(t *testing.T) {
	solo := &SoloService{}
	for _, tc := range []struct {
		turn  soloTurn
		code  apperr.Code
		cause error
	}{
		{soloTurn{Text: "/skill"}, "skill_required", chatcmd.ErrSkillRequired},
		{soloTurn{Text: "/skill ../private"}, "skill_not_found", nil},
		{soloTurn{Text: "/new", Images: []models.PromptImage{{Name: "draft"}}}, "command_has_attachments", chatcmd.ErrAttachments},
		{soloTurn{Text: "/new", PreviewShared: true}, "command_context_shared", chatcmd.ErrSharedContext},
	} {
		var rejection *SoloError
		err := solo.prepareSoloCommand("agent", &tc.turn, false)
		if !errors.As(err, &rejection) || rejection.Code != tc.code {
			t.Fatalf("%q: expected %s, got %v", tc.turn.Text, tc.code, err)
		}
		if tc.cause != nil && !errors.Is(err, tc.cause) {
			t.Fatalf("%q: expected cause %v, got %v", tc.turn.Text, tc.cause, err)
		}
	}
}
