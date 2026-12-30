package service

import (
	"encoding/json"
	"log"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// wsClient 包装 gorilla WebSocket：每连接独立写锁，禁止并发 Write。
type wsClient struct {
	conn    *websocket.Conn
	turnID  string
	retired bool
	mu      sync.Mutex
}

func (w *wsClient) writeMessage(messageType int, data []byte, deadline time.Time) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.retired {
		return nil
	}
	if err := w.conn.SetWriteDeadline(deadline); err != nil {
		log.Printf("ws: SetWriteDeadline failed: %v", err)
		return err
	}
	return w.conn.WriteMessage(messageType, data)
}

func (w *wsClient) writeJSON(v any, deadline time.Time) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.writeJSONLocked(v, deadline)
}

func (w *wsClient) writeJSONLocked(v any, deadline time.Time) error {
	if w.retired {
		return nil
	}
	if err := w.conn.SetWriteDeadline(deadline); err != nil {
		log.Printf("ws: SetWriteDeadline failed: %v", err)
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return w.conn.WriteMessage(websocket.TextMessage, b)
}
