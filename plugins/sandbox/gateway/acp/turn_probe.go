package acp

import (
	"context"
	"crypto/rand"
	"time"

	"github.com/gorilla/websocket"
)

type turnProbe struct {
	conn *websocket.Conn
	id   string
	pong chan struct{}
}

func (c *ACPClient) sameChatTarget(target *ACPClient) bool {
	return c != nil && target != nil && c.runtimeBinding != "" && c.runtimeBinding == target.runtimeBinding &&
		c.host == target.host && c.port == target.port && c.password != "" && c.password == target.password &&
		c.chatID != "" && c.chatID == target.chatID
}

func (c *ACPClient) releasedLocked() bool {
	return c.conn != nil && c.connected && c.released.Load() && c.InFlightOpID() == ""
}

// ProbeReleased checks an idle private Turn connection against the current
// launch. This is only a readiness check. Each admission still requires a
// new signed chat binding and a matching Worker generation.
func (c *ACPClient) ProbeReleased(ctx context.Context, target *ACPClient) (ok bool) {
	if !c.sameChatTarget(target) || ctx.Err() != nil {
		return false
	}
	c.mu.Lock()
	if c.probe != nil || !c.releasedLocked() {
		c.mu.Unlock()
		return false
	}
	p := &turnProbe{conn: c.conn, id: rand.Text(), pong: make(chan struct{}, 1)}
	c.probe = p
	done := c.done
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.probe = nil
		if c.conn != p.conn || !c.releasedLocked() {
			ok = false
		} else if !ok {
			// A silent peer may still look connected. Force the next bind
			// to open a fresh channel before attempting any prompt write.
			c.released.Store(false)
		}
	}()

	probeCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	deadline, _ := probeCtx.Deadline()
	if err := p.conn.WriteControl(websocket.PingMessage, []byte(p.id), deadline); err != nil {
		return false
	}
	select {
	case <-p.pong:
		return probeCtx.Err() == nil
	case <-done:
	case <-probeCtx.Done():
	}
	return false
}

func (c *ACPClient) receivePong(conn *websocket.Conn, id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if p := c.probe; p != nil && p.conn == conn && p.id == id {
		select {
		case p.pong <- struct{}{}:
		default:
		}
	}
}
