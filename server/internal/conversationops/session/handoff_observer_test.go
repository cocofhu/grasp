package session

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gorilla/websocket"

	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
	"github.com/cocofhu/grasp/internal/gateway/sandboxtest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandboxops"
	"github.com/cocofhu/grasp/internal/tokenledger/ledgertest"
)

type delayedDispatchAgent struct {
	sandboxops.ProjectRuntime
	entered, release chan struct{}
}

func (g *delayedDispatchAgent) RunChat(ctx context.Context, row conversationapi.ChatBinding, text string, images []models.PromptImage, exec *models.ChatExecution, on func(json.RawMessage)) (*models.TokenUsage, models.TokenUsageByModel, error) {
	close(g.entered)
	<-g.release
	return g.ProjectRuntime.RunChat(ctx, row, text, images, exec, on)
}

// Pause the first dispatcher between CheckpointActive and the actual ACP write.
func TestRecoveredHandoffRejectsLateDispatch(t *testing.T) {
	var sends, observers atomic.Int32
	original, _ := sandboxtest.ACPServerFramesOnChat(t, func([]byte) { sends.Add(1) },
		map[string]any{"type": "prompt_begin"},
		map[string]any{"type": "session_update", "update": map[string]any{
			"sessionUpdate": "agent_message_chunk",
			"content":       map[string]any{"type": "text", "text": "completed"},
		}},
		map[string]any{"type": "prompt_done", "stopReason": "end_turn"},
	)
	defer original.Close()
	var observing atomic.Bool
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ws" || !observing.Load() {
			original.Config.Handler.ServeHTTP(w, r)
			return
		}
		up := websocket.Upgrader{}
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		// The resident chat exists but no chat operation has reached it yet.
		if id := r.URL.Query().Get("observeOp"); !strings.HasPrefix(id, "g-") || len(id) <= 2 {
			t.Errorf("missing operation on recovery: %q", id)
		}
		observers.Add(1)
		if err := conn.WriteJSON(map[string]any{"op": "connected", "chatId": r.URL.Query().Get("chat"), "sessionId": "native", "resumed": true, "eventLog": []any{}}); err != nil {
			t.Error(err)
		}
		_, _, _ = conn.ReadMessage()
	}))
	defer bridge.Close()
	s, src := readySourceAt(t, bridge.Listener.Addr().(*net.TCPAddr).Port)
	setGrants(t, s, "agent_handoff")
	env := s.env.(*SandboxService)
	delay := &delayedDispatchAgent{env, make(chan struct{}), make(chan struct{})}
	release := sync.OnceFunc(func() { close(delay.release) })
	defer release()
	s.SetProjects(s.projects, delay)
	target := runWorkspaceTool(t, s, src, "agent_handoff", map[string]any{"agentName": src.AgentName, "prompt": "review task"})
	id := target.TargetSessionID
	waitFor(t, "paused at send", func() bool {
		select {
		case <-delay.entered:
			return true
		default:
			return false
		}
	})
	observing.Store(true)
	env2 := NewSandboxService(s.db, env.Manager(), conversationFixtureAgentCatalog(s), nil, SandboxOptions{}, ledgertest.Writer(s.db))
	other := New(s.db, env2, s.agents, s.repositories)
	other.SetProjects(s.projects, env2)
	other.RestoreQueuedTurns()
	waitFor(t, "other observed", func() bool { return observers.Load() > 0 && other.findQueue(id).Idle() })
	pending, _ := pendingTurnCount(t, other, id)
	rows, err := other.Messages(id, src.UserID)
	if err != nil || len(rows) < 2 {
		t.Fatal(err, rows)
	}
	if pending != 0 || sends.Load() != 0 || rows[0].Status != models.ConversationMessageStatusStopped || rows[1].Status != models.ConversationMessageStatusStopped {
		t.Fatalf("unexpected recovery: pending=%d sends=%d status=%s/%s", pending, sends.Load(), rows[0].Status, rows[1].Status)
	}
	if err := other.Cancel(id, src.UserID); err != nil {
		t.Fatal(err)
	}
	observing.Store(false)
	release()
	waitFor(t, "old owner exits", s.findQueue(id).Idle)
	rows, err = other.Messages(id, src.UserID)
	if err != nil || len(rows) < 2 {
		t.Fatal(err, rows)
	}
	if c := env.SessionClient(id); c != nil {
		c.Close()
	}
	if sends.Load() != 0 || rows[1].Status != models.ConversationMessageStatusStopped || rows[1].Content != "" {
		t.Fatalf("late dispatch after cancellation: sends=%d status=%s reply=%q", sends.Load(), rows[1].Status, rows[1].Content)
	}
}
