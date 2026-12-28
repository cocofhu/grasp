package session

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/usage/ledgertest"
)

type delayedDispatchAgent struct {
	sandboxops.ProjectRuntime
	entered, release chan struct{}
}

func (g *delayedDispatchAgent) RunChat(ctx context.Context, row conversationapi.ChatBinding, text string, images []blob.PromptImage, exec *messageapi.ChatExecution, on func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
	close(g.entered)
	<-g.release
	return g.ProjectRuntime.RunChat(ctx, row, text, images, exec, on)
}

// Pause the first dispatcher between CheckpointActive and the actual ACP write.
func TestRecoveredHandoffRejectsLateDispatch(t *testing.T) {
	checkStartupHandoff(t, true)
}

func TestStartupLeavesLiveHandoffAtDispatch(t *testing.T) {
	checkStartupHandoff(t, false)
}

func handoffBridge(t *testing.T, sends, observers *atomic.Int32, observing *atomic.Bool) int {
	t.Helper()
	original, _ := sandboxtest.ACPServerFramesOnChat(t, func([]byte) { sends.Add(1) },
		map[string]any{"type": "prompt_begin"},
		map[string]any{"type": "session_update", "update": map[string]any{
			"sessionUpdate": "agent_message_chunk",
			"content":       map[string]any{"type": "text", "text": "completed"},
		}},
		map[string]any{"type": "prompt_done", "stopReason": "end_turn"},
	)
	t.Cleanup(original.Close)
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != link.TurnObservePath || !observing.Load() {
			original.Config.Handler.ServeHTTP(w, r)
			return
		}
		up := websocket.Upgrader{}
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.Close() }()
		// The resident chat exists but no chat operation has reached it yet.
		if id := r.URL.Query().Get("operation"); !link.IsTurnOperation(id) {
			t.Errorf("missing operation on recovery: %q", id)
		}
		observers.Add(1)
		retired := sandboxtest.TurnSnapshot(r, nil)
		retired["op"] = link.TurnRetired
		delete(retired, "running")
		if err := conn.WriteJSON(retired); err != nil {
			t.Error(err)
		}
		_, _, _ = conn.ReadMessage()
	}))
	t.Cleanup(bridge.Close)
	return bridge.Listener.Addr().(*net.TCPAddr).Port
}

func checkStartupHandoff(t *testing.T, exited bool) {
	t.Helper()
	var sends, observers atomic.Int32
	var observing atomic.Bool
	port := handoffBridge(t, &sends, &observers, &observing)
	s, src := readySourceAt(t, port)
	setGrants(t, s, "send_message")
	env := s.env.(*SandboxService)
	delay := &delayedDispatchAgent{env, make(chan struct{}), make(chan struct{})}
	release := sync.OnceFunc(func() { close(delay.release) })
	defer release()
	s.SetProjects(s.projects, delay)
	args := map[string]any{"requestId": "startup", "agentName": src.AgentName, "prompt": "review task"}
	target := runWorkspaceTool(t, s.firstTurnFixture, src, args)
	id := target.TargetSessionID
	waitFor(t, "paused at send", func() bool {
		select {
		case <-delay.entered:
			return true
		default:
			return false
		}
	})
	if exited {
		leaveAbandonedHead(t, s, id)
	}
	observing.Store(true)
	env2 := NewSandboxService(sandboxtest.ResidentStores(s.db), env.Manager(), conversationFixtureAgentCatalog(s), nil, SandboxOptions{}, ledgertest.Writer(s.db))
	other := New(s.db, env2, s.agents, s.repositories)
	other.SetProjects(s.projects, env2)
	other.RestoreQueuedTurns()
	if !exited {
		if other.findQueue(id) != nil || other.runtime.Deferred(id) || observers.Load() != 0 {
			t.Fatal("startup took over an activation whose lock is still held")
		}
		observing.Store(false)
		release()
		waitFor(t, "original handoff completes", s.findQueue(id).Idle)
		if c := env.SessionClient(id); c != nil {
			c.Close()
		}
		retry := runWorkspaceTool(t, other.firstTurnFixture, src, args)
		rows, err := other.Messages(id, src.UserID)
		if err != nil || len(rows) != 2 || sends.Load() != 1 || rows[1].Content != "completed" ||
			rows[1].Status != messageapi.ConversationMessageStatusOK || retry.TargetSessionID != id {
			t.Fatalf("handoff sends=%d rows=%+v retry=%v err=%v", sends.Load(), rows, retry, err)
		}
		return
	}
	waitFor(t, "other observed", func() bool { return observers.Load() > 0 && other.findQueue(id).Idle() })
	pending, _ := pendingTurnCount(t, other, id)
	rows, err := other.Messages(id, src.UserID)
	if err != nil || len(rows) < 2 {
		t.Fatal(err, rows)
	}
	if pending != 0 || sends.Load() != 0 || rows[0].Status != messageapi.ConversationMessageStatusStopped || rows[1].Status != messageapi.ConversationMessageStatusStopped {
		t.Fatalf("unexpected recovery: pending=%d sends=%d status=%s/%s", pending, sends.Load(), rows[0].Status, rows[1].Status)
	}
	if err := cancelFixtureTurn(t, other, id, src.UserID, rows[0].ID); err != nil {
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
	if sends.Load() != 0 || rows[1].Status != messageapi.ConversationMessageStatusStopped || rows[1].Content != "" {
		t.Fatalf("late dispatch after cancellation: sends=%d status=%s reply=%q", sends.Load(), rows[1].Status, rows[1].Content)
	}
}
