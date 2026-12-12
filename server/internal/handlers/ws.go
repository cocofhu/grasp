package handlers

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/cocofhu/grasp/internal/handlers/internal/workflowchat"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/rs/zerolog/log"
)

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

const (
	eventPingPeriod = 25 * time.Second
	eventPongWait   = 60 * time.Second
)

// A successful TCP write does not prove that the browser is still reachable.
// Require pong replies, and send a data heartbeat too so browser JavaScript
// can detect a dead downstream (protocol ping/pong is hidden by its WS API).
func configureEventHeartbeat(conn *websocket.Conn, pongWait time.Duration) {
	_ = conn.SetReadDeadline(time.Now().Add(pongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(pongWait))
	})
}

func writeEventHeartbeat(conn *websocket.Conn, write func([]byte) error) error {
	if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); err != nil {
		return err
	}
	return write([]byte(`{"type":"heartbeat"}`))
}

// RunEvents sends the current snapshot, then streams workflow progress.
func (h *Handlers) RunEvents(c *gin.Context) {
	if h.Auth != nil {
		if _, ok := h.Auth.RequireSession(c); !ok {
			return
		}
	}
	runID := c.Param("id")
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		// Upgrade writes its own HTTP error response; log at debug since a
		// failed handshake is usually a client/proxy issue, not a server fault.
		log.Debug().Str("run_id", runID).Err(err).Msg("run events websocket upgrade failed")
		return
	}
	defer func() { _ = conn.Close() }()
	w := &wsWriter{conn: conn}
	configureEventHeartbeat(conn, eventPongWait)

	ch, unsub := h.Eng.Broker().Subscribe(runID)
	defer unsub()

	// Send a snapshot of the current run on connect.
	if run, ok := h.Runs.Get(runID); ok {
		if b, err := json.Marshal(gin.H{"type": "snapshot", "run": h.runDetailForCaller(c, run)}); err == nil {
			_ = w.write(b)
		}
	}
	ping := h.tickers.NewTicker(eventPingPeriod)
	defer ping.Stop()

	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		workflowchat.ReadRunControls(conn, eventPongWait, nil)
	}()

	for {
		select {
		case <-ping.Done():
			return
		case <-readDone:
			return
		case msg, open := <-ch:
			if !open {
				return
			}
			if err := w.write(msg); err != nil {
				return
			}
		case <-ping.C:
			if err := writeEventHeartbeat(conn, w.write); err != nil {
				return
			}
		}
	}
}
