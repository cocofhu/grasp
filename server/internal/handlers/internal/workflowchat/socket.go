package workflowchat

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/shutdown"
)

const (
	pongWait   = 40 * time.Second
	pingPeriod = 25 * time.Second
	cancelTurn = "cancel"
)

// Socket serves the existing Solo transcript frames. Cancel is nil for viewers.
type Socket struct {
	Upgrader    websocket.Upgrader
	ExpiresAt   time.Time
	SandboxID   uint
	Tickers     *shutdown.Tickers
	Events      <-chan chatsession.Event
	Unsubscribe func()
	Pump        func(*websocket.Conn, <-chan chatsession.Event, func(any) error, <-chan time.Time, <-chan struct{})
	Write       func(*websocket.Conn, any) error
	Cancel      func(turnID string) error
}

func (s Socket) Serve(c *gin.Context) {
	defer s.Unsubscribe()
	conn, err := s.Upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	if !s.ExpiresAt.IsZero() {
		expiry := time.AfterFunc(time.Until(s.ExpiresAt), func() { _ = conn.Close() })
		defer expiry.Stop()
	}
	_ = conn.SetReadDeadline(time.Now().Add(pongWait))
	conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(pongWait)) })

	writeDone := make(chan struct{})
	go func() {
		defer close(writeDone)
		ping := s.Tickers.NewTicker(pingPeriod)
		defer ping.Stop()
		s.Pump(conn, s.Events, func(v any) error {
			if s.SandboxID != 0 {
				frame, _ := v.(map[string]any)
				if id, ok := frame["sandboxId"].(uint); ok && (id != s.SandboxID || frame["status"] != string(models.SoloStatusRunning)) {
					return errors.New("Solo preview sandbox changed")
				}
			}
			return s.Write(conn, v)
		}, ping.C, ping.Done())
	}()
	s.read(conn)
	// Close before joining the writer, which may be blocked on a slow viewer.
	s.Unsubscribe()
	_ = conn.Close()
	<-writeDone
}

func (s Socket) read(conn *websocket.Conn) {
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
			Type   string
			TurnID string
		}
		if json.Unmarshal(data, &message) == nil && message.Type == cancelTurn {
			if err := s.Cancel(message.TurnID); err != nil {
				// Legacy clients optimistically clear the queue. A reconnect forces
				// a new authorized snapshot without a second data writer on the socket.
				_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseTryAgainLater, "cancel failed"), time.Now().Add(time.Second))
				return
			}
		}
	}
}

// ReadRunControls keeps the run socket's heartbeat while a caller reads its controls.
func ReadRunControls(conn *websocket.Conn, pongTimeout time.Duration, handle func([]byte)) {
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			_ = conn.Close()
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(pongTimeout))
		if handle != nil {
			handle(data)
		}
	}
}
