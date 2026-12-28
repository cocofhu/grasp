package routes

import (
	"context"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

// Server binary messages carry a single stream tag. Browser input stays raw RFB.
const (
	desktopRFB byte = 1
	desktopPCM byte = 2
)

// Gorilla permits one writer. Apply backpressure to lossless RFB, but skip
// real-time audio when the browser is still consuming an earlier frame.
type desktopOutput struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

func (o *desktopOutput) writeJSON(v any) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	_ = o.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return o.conn.WriteJSON(v)
}

func (o *desktopOutput) screen(data []byte) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	_ = o.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return o.conn.WriteMessage(websocket.BinaryMessage, append([]byte{desktopRFB}, data...))
}

func (o *desktopOutput) sound(data []byte) error {
	if !o.mu.TryLock() {
		return nil
	}
	defer o.mu.Unlock()
	_ = o.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return o.conn.WriteMessage(websocket.BinaryMessage, append([]byte{desktopPCM}, data...))
}

type audioRequest struct {
	ctx    context.Context
	viewer string
	id     int
	on     bool
}

type audioOpener func(context.Context) (*websocket.Conn, error)

// Only the socket reader changes the selection. A single worker serializes
// audio attempts and acknowledgements. Toggling never queues dials behind a
// slow handshake or blocks the RFB reader on a Gateway call.
func desktopAudioControl(ctx context.Context, viewer string, out *desktopOutput, open audioOpener) func(vncClientMsg) {
	var pending chan audioRequest
	var cancel context.CancelFunc
	return func(m vncClientMsg) {
		if m.Viewer != viewer || m.ID <= 0 {
			_ = out.audioStatus(m.Viewer, m.ID, false)
			return
		}
		if pending == nil {
			pending = make(chan audioRequest, 1)
			go out.runAudio(ctx, pending, open)
		}
		if cancel != nil {
			cancel()
		}
		select {
		case <-pending:
		default:
		}
		var attempt context.Context
		attempt, cancel = context.WithCancel(ctx)
		pending <- audioRequest{ctx: attempt, viewer: m.Viewer, id: m.ID, on: m.On}
	}
}

// Request IDs restart with each viewer. Echo the sender even on rejection.
func (o *desktopOutput) audioStatus(viewer string, id int, on bool) error {
	return o.writeJSON(gin.H{"type": "audio", "viewer": viewer, "id": id, "on": on})
}

func (o *desktopOutput) runAudio(ctx context.Context, requests <-chan audioRequest, open audioOpener) {
	for {
		select {
		case <-ctx.Done():
			return
		case req := <-requests:
			if req.on && req.ctx.Err() == nil {
				o.relayAudio(req, open)
			}
			if req.ctx.Err() == nil {
				_ = o.audioStatus(req.viewer, req.id, false)
			}
		}
	}
}

func (o *desktopOutput) relayAudio(req audioRequest, open audioOpener) {
	up, err := open(req.ctx)
	if err != nil {
		return
	}
	defer func() { _ = up.Close() }()
	stop := context.AfterFunc(req.ctx, func() { _ = up.Close() })
	defer stop()
	if req.ctx.Err() != nil || o.audioStatus(req.viewer, req.id, true) != nil {
		return
	}
	for {
		kind, data, err := up.ReadMessage()
		if err != nil || req.ctx.Err() != nil {
			return
		}
		if kind == websocket.BinaryMessage && o.sound(data) != nil {
			return
		}
	}
}
