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

	"github.com/cocofhu/grasp/internal/models"
	solomodule "github.com/cocofhu/grasp/internal/solo"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
	"github.com/gorilla/websocket"
)

func TestSoloNativeCompactStaysInThread(t *testing.T) {
	for _, mode := range []string{"completed", "failed", "missing", "disconnect", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			var calls, restarts atomic.Int32
			var mu sync.Mutex
			var history []map[string]any
			ordinary := make(chan string, 8)
			mux := http.NewServeMux()
			mux.HandleFunc("/api/login", func(w http.ResponseWriter, _ *http.Request) {
				http.SetCookie(w, &http.Cookie{Name: "agentchat_session", Value: "test-cookie", Path: "/"})
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
				up := websocket.Upgrader{}
				c, err := up.Upgrade(w, r, nil)
				if err != nil {
					return
				}
				defer func() { _ = c.Close() }()
				for {
					var cmd struct{ Op, OpID, CompactGeneration, Text, Content string }
					if c.ReadJSON(&cmd) != nil {
						return
					}
					switch cmd.Op {
					case "restart_agent":
						restarts.Add(1)
						fallthrough
					case "connect":
						mu.Lock()
						_ = c.WriteJSON(map[string]any{"op": "connected", "sessionId": "original", "compactGeneration": "same-process", "capabilities": map[string]bool{"compact": true}, "eventLog": history})
						mu.Unlock()
						_ = c.WriteJSON(map[string]any{"op": "queue_state", "busy": false})
					case "chat", "compact":
						done := map[string]any{"type": "prompt_done", "opId": cmd.OpID, "stopReason": "end_turn"}
						if cmd.Op == "chat" {
							ordinary <- cmd.Content
							_ = c.WriteJSON(map[string]any{"op": "event", "opId": cmd.OpID, "data": map[string]any{"type": "session_update", "update": map[string]any{
								"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "ok"},
							}}})
						} else {
							if cmd.OpID == "" || cmd.Text != "" || cmd.Content != "" || cmd.CompactGeneration != "same-process" {
								t.Error("invalid compact control frame")
							}
							calls.Add(1)
							state := mode
							if mode == "disconnect" {
								state = "completed"
							}
							ev := map[string]any{"type": "context_command", "command": "/compact", "opId": cmd.OpID, "compaction": map[string]any{"state": state, "beforeTokens": 900, "afterTokens": 230}}
							if mode == "disconnect" {
								mu.Lock()
								history = []map[string]any{{"type": "prompt_begin", "opId": cmd.OpID}, ev, done}
								mu.Unlock()
								return
							}
							if mode != "missing" {
								_ = c.WriteJSON(map[string]any{"op": "event", "opId": cmd.OpID, "data": ev})
							}
						}
						_ = c.WriteJSON(map[string]any{"op": "event", "opId": cmd.OpID, "data": done})
					}
				}
			})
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
			if calls.Load() != 1 || restarts.Load() != 0 || len(ordinary) != 2 || <-ordinary != "remember" || <-ordinary != "continue" {
				t.Fatalf("calls %d, restarts %d", calls.Load(), restarts.Load())
			}
			if err := solo.FinishCompaction(view.ID, marker.ID, solomodule.Compaction{State: "unsupported"}); err != nil {
				t.Fatal(err)
			}
			row, err := solo.Load(view.ID)
			if err != nil || row.ContextResetPending != "" {
				t.Fatalf("unexpected reset after %s", mode)
			}
		})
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
