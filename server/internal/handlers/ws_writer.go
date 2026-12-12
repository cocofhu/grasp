package handlers

import (
	"sync"
	"time"

	"github.com/gorilla/websocket"
	// wsWriter serializes writes on a websocket shared by the event loop and
	// page-bridge frames sent from tool-call goroutines.
)

const wsWriteTimeout = 10 * time.Second

type wsWriter struct {
	mu   sync.Mutex
	conn *websocket.Conn
}

func (w *wsWriter) write(b []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	_ = w.conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
	return w.conn.WriteMessage(websocket.TextMessage, b)
}
