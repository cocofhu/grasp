package resident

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

	"github.com/cocofhu/grasp/internal/models"
	solomodule "github.com/cocofhu/grasp/internal/solo"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
)

type compactFixture struct {
	t               *testing.T
	mode            string
	calls, restarts atomic.Int32
	ordinary        chan string
	mu              sync.Mutex
	history         []map[string]any
}

type compactFrame struct {
	Op, OpID, CompactGeneration, Text, Content string
}

func (f *compactFixture) serve(w http.ResponseWriter, r *http.Request) {
	up := websocket.Upgrader{}
	c, err := up.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer func() { _ = c.Close() }()
	for {
		var cmd compactFrame
		if c.ReadJSON(&cmd) != nil {
			return
		}
		switch cmd.Op {
		case "restart_agent":
			f.restarts.Add(1)
			fallthrough
		case "connect":
			f.mu.Lock()
			_ = c.WriteJSON(map[string]any{"op": "connected", "sessionId": "original", "compactGeneration": "same-process", "capabilities": map[string]bool{"compact": true}, "eventLog": f.history})
			f.mu.Unlock()
			_ = c.WriteJSON(map[string]any{"op": "queue_state", "busy": false})
		case "chat", "compact":
			if !f.reply(c, cmd) {
				return
			}
		}
	}
}

// Returning false drops the socket after saving the result for replay.
func (f *compactFixture) reply(c *websocket.Conn, cmd compactFrame) bool {
	send := func(data map[string]any) {
		_ = c.WriteJSON(map[string]any{"op": "event", "opId": cmd.OpID, "data": data})
	}
	done := map[string]any{"type": "prompt_done", "opId": cmd.OpID, "stopReason": "end_turn"}
	if cmd.Op == "chat" {
		f.ordinary <- cmd.Content
		send(map[string]any{"type": "session_update", "update": map[string]any{
			"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "ok"},
		}})
		send(done)
		return true
	}
	if cmd.OpID == "" || cmd.Text != "" || cmd.Content != "" || cmd.CompactGeneration != "same-process" {
		f.t.Error("invalid compact control frame")
	}
	f.calls.Add(1)
	state := f.mode
	if f.mode == "disconnect" {
		state = "completed"
	}
	ev := map[string]any{"type": "context_command", "command": "/compact", "opId": cmd.OpID, "compaction": map[string]any{"state": state, "beforeTokens": 900, "afterTokens": 230}}
	if f.mode == "disconnect" {
		f.mu.Lock()
		f.history = []map[string]any{{"type": "prompt_begin", "opId": cmd.OpID}, ev, done}
		f.mu.Unlock()
		return false
	}
	if f.mode != "missing" {
		send(ev)
	}
	send(done)
	return true
}

func TestSoloNativeCompactStaysInThread(t *testing.T) {
	for _, mode := range []string{"completed", "failed", "missing", "disconnect", "cancelled"} {
		t.Run(mode, func(t *testing.T) { checkNativeCompact(t, mode) })
	}
}

func checkNativeCompact(t *testing.T, mode string) {
	bridge := &compactFixture{t: t, mode: mode, ordinary: make(chan string, 8)}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/login", func(w http.ResponseWriter, _ *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "agentchat_session", Value: "test-cookie", Path: "/"})
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("/ws", bridge.serve)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	solo, _, _, _ := newSoloFixture(t, srv.Listener.Addr().(*net.TCPAddr).Port, 3)
	ctx := t.Context()
	view, err := solo.Create(ctx, "alice", solosession.SoloCreateInput{AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"remember", "/compact", "continue"} {
		if _, err := solo.SendWithReferences(view.ID, "alice", text, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, "compact and follow-up", func() bool {
		state, err := solo.Get(ctx, view.ID, "alice")
		return err == nil && !state.Busy && state.Waiting == 0
	})
	messages, err := solo.Messages(view.ID, "alice")
	if err != nil || len(messages) != 5 {
		t.Fatalf("messages = %d: %v", len(messages), err)
	}
	marker := messages[2]
	want := mode
	if mode == "missing" {
		want = "unknown"
	}
	if mode == "disconnect" {
		want = "completed"
	}
	checkCompact(t, marker, "native", want)
	if bridge.calls.Load() != 1 || bridge.restarts.Load() != 0 || len(bridge.ordinary) != 2 || <-bridge.ordinary != "remember" || <-bridge.ordinary != "continue" {
		t.Fatalf("calls %d, restarts %d", bridge.calls.Load(), bridge.restarts.Load())
	}
	if err := solo.FinishCompaction(view.ID, marker.ID, solomodule.Compaction{State: "unsupported"}); err != nil {
		t.Fatal(err)
	}
	row, err := solo.Load(view.ID)
	if err != nil || row.ContextResetPending != "" {
		t.Fatalf("unexpected reset after %s", mode)
	}
}

func checkCompact(t *testing.T, m models.SoloMessage, mode, state string) {
	t.Helper()
	var event solomodule.Compaction
	if m.Status != models.SoloMessageStatusContextCompact || len(m.Events) != 1 || json.Unmarshal(m.Events[0], &event) != nil ||
		string(event.Mode) != mode || string(event.State) != state || event.OpID != m.ID || event.Revision < 1 {
		t.Fatalf("expected %s/%s, got %s %s", mode, state, m.Status, m.Events)
	}
}

func TestSoloCompactDoesNotUndoNew(t *testing.T) {
	acp, port := fakeACPServerFramesOnChat(t, nil, map[string]any{"type": "prompt_done"})
	t.Cleanup(acp.Close)
	solo, _, _, _ := newSoloFixture(t, port, 3)
	view, err := solo.Create(context.Background(), "alice", solosession.SoloCreateInput{AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"/compact", "hello", "/compact", "/compact", "/new", "/compact"} {
		if _, err := solo.SendWithReferences(view.ID, "alice", text, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, "context commands", func() bool {
		state, err := solo.Get(t.Context(), view.ID, "alice")
		return err == nil && !state.Busy && state.Waiting == 0
	})
	row, err := solo.Load(view.ID)
	if err != nil || row.ContextResetPending != models.ContextCommandNew {
		t.Fatal("lost /new")
	}
	messages, err := solo.Messages(view.ID, "alice")
	if err != nil {
		t.Fatal(err)
	}
	var commands []models.SoloMessage
	for _, m := range messages {
		if m.Status == models.SoloMessageStatusContextCompact {
			commands = append(commands, m)
		}
	}
	if len(commands) != 4 {
		t.Fatalf("markers=%d", len(commands))
	}
	checkCompact(t, commands[0], "native", "skipped")
	checkCompact(t, commands[1], "excerpt", "superseded")
	checkCompact(t, commands[2], "excerpt", "superseded")
	checkCompact(t, commands[3], "native", "skipped")
}
