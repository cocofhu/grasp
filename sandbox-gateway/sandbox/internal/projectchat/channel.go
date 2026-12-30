package projectchat

import (
	"bytes"
	"encoding/json"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
)

// Only the private, operation-bound Turn listener installs this context.
// A session connection, an observer or a browser cannot opt into reuse.
func reusableStart(r *http.Request) bool {
	if r.URL.Path != link.TurnStartPath || r.URL.Query().Get("reuse") != link.TurnReuseV1 || r.Header.Get(generationHeader) == "" {
		return false
	}
	_, private := r.Context().Value(platformKey{}).(turnAccess)
	return private
}

// Terminate both sockets here. In contrast to a transparent reverse proxy,
// the supervisor must consume the grant on every subsequent start. Never
// forward private headers, cookies or a binary envelope to the Worker.
func (w *worker) serveChannel(dst http.ResponseWriter, r *http.Request, idle time.Duration) {
	dial := websocket.Dialer{NetDialContext: w.transport.DialContext, HandshakeTimeout: 15 * time.Second}
	h := http.Header{}
	h.Set("X-Grasp-Worker", w.token)
	h.Set(generationHeader, w.generation)
	child, resp, err := dial.DialContext(r.Context(), "ws://worker"+r.URL.RequestURI(), h)
	if err != nil {
		if resp != nil {
			_ = resp.Body.Close()
		}
		http.Error(dst, "worker unavailable", http.StatusBadGateway)
		return
	}
	defer func() { _ = child.Close() }()
	up := websocket.Upgrader{}
	head := http.Header{}
	head.Set(link.TurnReuseHeader, link.TurnReuseV1)
	controller, err := up.Upgrade(dst, r, head)
	if err != nil {
		return
	}
	defer func() { _ = controller.Close() }()
	grant, _ := r.Context().Value(platformKey{}).(turnAccess)
	ch := turnChannel{worker: w, chat: r.URL.Query().Get("chat"), id: grant.operation, epoch: grant.epoch}
	ch.relay(controller, child, idle)
}

type turnChannel struct {
	worker   *worker
	chat     string
	id       string
	epoch    int64
	started  bool
	released atomic.Pointer[link.TurnDelivery]
}

func (ch *turnChannel) relay(controller, child *websocket.Conn, idle time.Duration) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() { _ = controller.Close() }()
		ch.forwardReplies(controller, child, idle)
	}()
	for {
		kind, msg, err := controller.ReadMessage()
		if err != nil {
			break
		}
		payload := ch.command(kind, msg)
		if payload == nil || !channelWrite(child, payload) {
			break
		}
	}
	_ = controller.Close()
	_ = child.Close()
	<-done
}

func channelWrite(dst *websocket.Conn, msg []byte) bool {
	return dst.SetWriteDeadline(time.Now().Add(30*time.Second)) == nil &&
		dst.WriteMessage(websocket.TextMessage, msg) == nil
}

// The idle timer covers only the interval between operations. A turn can
// run for longer than the idle window. A late timer cannot close its socket.
func (ch *turnChannel) forwardReplies(controller, child *websocket.Conn, idle time.Duration) {
	var timer *time.Timer
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	for {
		kind, msg, err := child.ReadMessage()
		if err != nil || kind != websocket.TextMessage {
			return
		}
		if bytes.Contains(msg, []byte(link.TurnReleased)) {
			var ack link.TurnDelivery
			if json.Unmarshal(msg, &ack) == nil && ack.Op == link.TurnReleased {
				if timer != nil {
					timer.Stop()
				}
				ch.released.Store(&ack)
				timer = time.AfterFunc(idle, func() {
					if ch.released.CompareAndSwap(&ack, nil) {
						_ = controller.Close()
					}
				})
			}
		}
		if !channelWrite(controller, msg) {
			return
		}
	}
}

// The first operation was authorized on upgrade. Each subsequent one
// requires a matching release, a fresh epoch and a new grant, even when
// the tool set becomes empty. Controls remain bound to the active ID.
func (ch *turnChannel) command(kind int, raw []byte) []byte {
	var next link.NextTurn
	fresh := kind == websocket.BinaryMessage
	if fresh {
		released := ch.released.Swap(nil)
		if released == nil || released.OpID != ch.id || released.Epoch != ch.epoch || released.Generation != ch.worker.generation || released.ChatID != ch.chat {
			return nil
		}
		if json.Unmarshal(raw, &next) != nil || !validGrant(next.Endpoint, next.Authorization) {
			return nil
		}
		raw = next.Command
	}
	var msg struct {
		Op    string
		OpID  string
		Epoch int64
	}
	if json.Unmarshal(raw, &msg) != nil {
		return nil
	}
	if fresh {
		if msg.Op != link.TurnStart || !link.IsTurnOperation(msg.OpID) || msg.OpID == ch.id || msg.Epoch <= ch.epoch {
			return nil
		}
		if !ch.worker.platform.bindGrant(turnAccess{operation: msg.OpID, epoch: msg.Epoch, endpoint: next.Endpoint, authorization: next.Authorization}) {
			return nil
		}
		ch.id, ch.epoch = msg.OpID, msg.Epoch
		return raw
	}
	if kind != websocket.TextMessage || msg.OpID != ch.id || msg.Epoch != ch.epoch {
		return nil
	}
	if !ch.started && msg.Op == link.TurnStart {
		ch.started = true
		return raw
	}
	if ch.started && (msg.Op == "cancel" || msg.Op == "steer" || msg.Op == link.TurnAck) {
		return raw
	}
	return nil
}
