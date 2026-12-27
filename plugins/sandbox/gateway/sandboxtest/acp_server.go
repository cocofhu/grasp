package sandboxtest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
)

// ACPServer prepares chats on /ws and acknowledges managed prompts on their
// operation-bound streams. Only standalone clients can send input on /ws.
func ACPServer(t *testing.T) (*httptest.Server, int) {
	return ACPServerWithConnectGate(t, nil)
}

func ACPServerWithConnectGate(t *testing.T, gate <-chan struct{}) (*httptest.Server, int) {
	t.Helper()
	return ACPServerGatedStream(t, nil, false, gate,
		map[string]any{
			"type": "session_update",
			"update": map[string]any{
				"sessionUpdate": "agent_message_chunk",
				"content":       map[string]any{"type": "text", "text": "hi"},
			},
		},
		map[string]any{"type": "prompt_done"},
	)
}

// ACPServerFrames sends the supplied event bodies for each chat, through
// the real ACP client's WebSocket and dispatch path.
func ACPServerFrames(t *testing.T, frames ...map[string]any) (*httptest.Server, int) {
	t.Helper()
	return ACPServerFramesOnChat(t, nil, frames...)
}

func ACPServerFramesOnChat(t *testing.T, onChat func([]byte), frames ...map[string]any) (*httptest.Server, int) {
	return ACPServerStream(t, onChat, false, frames...)
}

func ACPServerStream(t *testing.T, onChat func([]byte), closeAfterChat bool, frames ...map[string]any) (*httptest.Server, int) {
	t.Helper()
	return ACPServerGatedStream(t, onChat, closeAfterChat, nil, frames...)
}

type acpFixture struct {
	*http.ServeMux
	mu        sync.Mutex
	completed map[string]link.TurnDelivery
	observed  []link.TurnDelivery
}

// ObservedTurnACKs returns ACKs received on receipt-only connections.
func ObservedTurnACKs(server *httptest.Server) []link.TurnDelivery {
	f := server.Config.Handler.(*acpFixture)
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.observed)
}

func ACPServerGatedStream(t *testing.T, onChat func([]byte), closeAfterChat bool, gate <-chan struct{}, frames ...map[string]any) (*httptest.Server, int) {
	t.Helper()
	up := websocket.Upgrader{}
	mux := &acpFixture{ServeMux: http.NewServeMux(), completed: make(map[string]link.TurnDelivery)}
	// Mirror the real bridge's unified-auth login: hand out a session cookie so
	// the platform's WaitForACPReady / ACP client can authenticate before /ws.
	mux.HandleFunc("/api/login", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "agentchat_session", Value: "test-cookie", Path: "/", HttpOnly: true, Secure: true})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"next":"/"}`))
	})
	mux.HandleFunc("PUT /api/chat-bindings/{chatID}", func(w http.ResponseWriter, r *http.Request) {
		var binding struct {
			CWD string `json:"cwd"`
		}
		if err := json.NewDecoder(r.Body).Decode(&binding); err != nil || binding.CWD == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("X-Grasp-Generation", "fixture-"+r.PathValue("chatID"))
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("DELETE /api/chat-bindings/{chatID}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	socket := func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		if r.URL.Path == link.TurnObservePath {
			mux.confirm(c, r)
			return
		}
		mux.streamACPFrames(c, r, onChat, closeAfterChat, gate, frames)
	}
	mux.HandleFunc("/ws", socket)
	mux.HandleFunc(link.TurnStartPath, socket)
	mux.HandleFunc(link.TurnObservePath, socket)
	srv := httptest.NewServer(mux)
	_, portStr, _ := strings.Cut(srv.Listener.Addr().String(), ":")
	port, _ := strconv.Atoi(portStr)
	return srv, port
}

func (f *acpFixture) streamACPFrames(c *websocket.Conn, r *http.Request, onChat func([]byte), closeAfterChat bool, gate <-chan struct{}, frames []map[string]any) {
	generation := 1
	for {
		_, msg, err := c.ReadMessage()
		if err != nil {
			return
		}
		var m struct {
			link.TurnDelivery
			ConnectID string `json:"connectId"`
		}
		_ = json.Unmarshal(msg, &m)
		const connect, restart, chat = "connect", "restart_agent", "chat"
		switch m.Op {
		case link.TurnAck:
			_ = writeRelease(c, r, m.TurnDelivery)
		case connect:
			if gate != nil {
				select {
				case <-gate:
				case <-r.Context().Done():
					return
				}
			}
			_ = c.WriteJSON(map[string]any{"op": "connected", "connectId": m.ConnectID, "resumed": false, "sessionId": fmt.Sprintf("sess-%d", generation)})
		case restart:
			generation++
			_ = c.WriteJSON(map[string]any{"op": "connected", "connectId": m.ConnectID, "resumed": false, "sessionId": fmt.Sprintf("sess-%d", generation)})
		case link.TurnStart, chat:
			if !acceptFixturePrompt(c, r, m.Op, m.OpID) {
				return
			}
			if onChat != nil {
				onChat(msg)
			}
			if !f.sendFrames(c, r, m.TurnDelivery, frames) || closeAfterChat {
				return
			}
		}
	}
}

func (f *acpFixture) sendFrames(c *websocket.Conn, r *http.Request, start link.TurnDelivery, frames []map[string]any) bool {
	for i, frame := range frames {
		if start.Op == link.TurnStart && frame["type"] == "prompt_done" {
			d := link.TurnDelivery{Op: link.TurnConfirm, OpID: start.OpID, Epoch: start.Epoch,
				ChatID: r.URL.Query().Get("chat"), Generation: r.Header.Get("X-Grasp-Generation"), Position: i + 1}
			f.mu.Lock()
			f.completed[d.ChatID] = d
			f.mu.Unlock()
		}
		if err := c.WriteJSON(map[string]any{"op": "event", "turnSeq": i + 1, "opId": start.OpID, "data": frame}); err != nil {
			return false
		}
	}
	return true
}

// A successor can only acknowledge the original completion. Never read a
// prompt or replay a frame on this connection.
func (f *acpFixture) confirm(c *websocket.Conn, r *http.Request) {
	q := r.URL.Query()
	f.mu.Lock()
	d, ok := f.completed[q.Get("chat")]
	f.mu.Unlock()
	epoch, err := strconv.ParseInt(q.Get("epoch"), 10, 64)
	if !ok || err != nil || epoch <= d.Epoch || q.Get("final") != "1" || q.Has("receiptCallId") ||
		q.Get("operation") != d.OpID || q.Get("after") != strconv.Itoa(d.Position) || r.Header.Get("X-Grasp-Generation") != d.Generation {
		return
	}
	d.Epoch = epoch
	var ack link.TurnDelivery
	if c.WriteJSON(d) != nil || c.ReadJSON(&ack) != nil || ack.Position != d.Position || !ValidDelivery(ack, r) {
		return
	}
	f.mu.Lock()
	f.observed = append(f.observed, ack)
	f.mu.Unlock()
	ack.Op = link.TurnReleased
	_ = c.WriteJSON(ack)
}

func acceptFixturePrompt(c *websocket.Conn, r *http.Request, op, id string) bool {
	if op != link.TurnStart {
		return r.URL.Path == "/ws" && r.URL.Query().Get("chat") == ""
	}
	if id != r.URL.Query().Get("operation") || r.URL.Path != link.TurnStartPath {
		return false
	}
	return c.WriteJSON(TurnSnapshot(r, nil)) == nil
}

// TurnSnapshot produces a worker admission receipt bound to this request.
// A non-nil event log models a completed turn, otherwise it is still running.
func TurnSnapshot(r *http.Request, events any) map[string]any {
	epoch, _ := strconv.ParseInt(r.URL.Query().Get("epoch"), 10, 64)
	op := r.URL.Query().Get("operation")
	after, _ := strconv.Atoi(r.URL.Query().Get("after"))
	reply := map[string]any{"after": after, "op": link.TurnAccepted, "opId": op, "generation": r.Header.Get("X-Grasp-Generation"), "epoch": epoch, "sessionId": "native", "chatId": r.URL.Query().Get("chat"), "resumed": true}
	if events == nil {
		reply["running"] = map[string]string{"opId": op}
	} else {
		reply["eventLog"] = events
	}
	return reply
}

// TurnEvents numbers a fixture's original operation log before transport.
func TurnEvents(events ...any) []map[string]any {
	out := make([]map[string]any, len(events))
	for i, event := range events {
		raw, _ := json.Marshal(event)
		_ = json.Unmarshal(raw, &out[i])
		out[i]["turnSeq"] = i + 1
	}
	return out
}

// ReleaseTurn emulates the worker's response to a committed reply.
// The observer has no permission to write another prompt or native command.
func ReleaseTurn(t *testing.T, c *websocket.Conn, r *http.Request) {
	t.Helper()
	var d link.TurnDelivery
	if c.ReadJSON(&d) != nil || !writeRelease(c, r, d) {
		t.Error("expected the original turn acknowledgement")
	}
}

func writeRelease(c *websocket.Conn, r *http.Request, d link.TurnDelivery) bool {
	if !ValidDelivery(d, r) {
		return false
	}
	d.Op = link.TurnReleased
	return c.WriteJSON(d) == nil
}

// ValidDelivery checks both the original operation and the observer's fence.
func ValidDelivery(d link.TurnDelivery, r *http.Request) bool {
	q := r.URL.Query()
	id, ok := strings.CutPrefix(d.ReplyID, "reply:")
	return ok && d.Op == link.TurnAck && d.Position > 0 && d.OpID == link.TurnOperation(id) &&
		d.OpID == q.Get("operation") && d.Generation == r.Header.Get("X-Grasp-Generation") &&
		d.ChatID == q.Get("chat") && strconv.FormatInt(d.Epoch, 10) == q.Get("epoch")
}
