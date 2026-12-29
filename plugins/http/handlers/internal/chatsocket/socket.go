package chatsocket

import (
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/kernel/lifecycle"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
)

const (
	pongWait   = 40 * time.Second
	pingPeriod = 25 * time.Second
	cancelTurn = "cancel"
)

// Socket serves the existing Conversation transcript frames. Cancel is nil for viewers.
type Socket struct {
	// Renew rechecks project access against current grants on this node.
	Renew       func() bool
	Upgrader    websocket.Upgrader
	ExpiresAt   time.Time
	SandboxID   uint
	Tickers     *lifecycle.Tickers
	Events      <-chan turnqueue.Event
	Unsubscribe func()
	Pump        func(*websocket.Conn, <-chan turnqueue.Event, func(any) error, <-chan time.Time, <-chan struct{})
	Write       func(*websocket.Conn, any) error
	Cancel      func(conversationopsapi.CancelInput) (conversationopsapi.CancelResult, error)
}

func (s Socket) Serve(c *gin.Context) {
	defer s.Unsubscribe()
	conn, err := s.Upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	if s.Renew != nil {
		done := make(chan struct{})
		defer close(done)
		go s.watchProject(conn, done)
	}
	if !s.ExpiresAt.IsZero() {
		expiry := time.AfterFunc(time.Until(s.ExpiresAt), func() { _ = conn.Close() })
		defer expiry.Stop()
	}
	_ = conn.SetReadDeadline(time.Now().Add(pongWait))
	conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(pongWait)) })

	// A control reply belongs only to the requester and has no replay cursor.
	// Serialize it with the subscription writer, including write deadlines.
	var mu sync.Mutex
	write := func(v any) error { mu.Lock(); defer mu.Unlock(); return s.Write(conn, v) }
	writeDone := make(chan struct{})
	go func() {
		defer close(writeDone)
		ping := s.Tickers.NewTicker(pingPeriod)
		defer ping.Stop()
		s.Pump(conn, s.Events, func(v any) error {
			if s.SandboxID != 0 {
				frame, _ := v.(map[string]any)
				if id, ok := frame["sandboxId"].(uint); ok && (id != s.SandboxID || frame["status"] != string(sessionstate.Running)) {
					return errors.New("conversation preview sandbox changed")
				}
			}
			return write(v)
		}, ping.C, ping.Done())
	}()
	s.read(conn, write)
	// Close before joining the writer, which may be blocked on a slow viewer.
	s.Unsubscribe()
	_ = conn.Close()
	<-writeDone
}

func (s Socket) watchProject(conn *websocket.Conn, done <-chan struct{}) {
	ticker := s.Tickers.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-ticker.Done():
			return
		case <-ticker.C:
			if !s.Renew() {
				_ = conn.Close()
				return
			}
		}
	}
}

func (s Socket) read(conn *websocket.Conn, write func(any) error) {
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(pongWait))
		if s.Cancel == nil || !s.ExpiresAt.IsZero() {
			continue
		}
		var message struct {
			Type string
			conversationopsapi.CancelInput
		}
		if json.Unmarshal(data, &message) == nil && message.Type == cancelTurn {
			result, err := s.Cancel(message.CancelInput)
			if err != nil {
				// Reconnect to get the authoritative queue snapshot after a failed cancel.
				_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseTryAgainLater, "cancel failed"), time.Now().Add(time.Second))
				return
			}
			if err := write(struct {
				Type string `json:"type"`
				conversationopsapi.CancelResult
			}{"cancel_ack", result}); err != nil {
				return
			}
		}
	}
}
