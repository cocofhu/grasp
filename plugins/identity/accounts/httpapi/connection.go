package httpapi

import (
	"bufio"
	"context"
	"net"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/plugins/identity/accounts/api"
	"github.com/cocofhu/grasp/plugins/storage/tenant"
)

func (s *HTTP) bindSession(c *gin.Context, sess *api.Session) {
	ctx := tenant.Bind(c.Request.Context(), tenant.Principal{TenantID: sess.TenantID, Subject: sess.Username, SessionID: sess.ID})
	c.Request = c.Request.WithContext(ctx)
	c.Set("auth_session", sess)
	c.Set("auth_username", sess.Username)
	if !websocket.IsWebSocketUpgrade(c.Request) {
		return
	}
	if _, ok := c.Writer.(*sessionWriter); ok {
		return
	}
	c.Writer = &sessionWriter{ResponseWriter: c.Writer, ctx: c.Request.Context(), sessions: s.ports.Sessions, sessionID: sess.ID, expiresAt: sess.ExpiresAt, tickers: &s.tickers}
}

// Wrapping the hijack covers Gorilla handlers and WebSockets forwarded by
// net/http's reverse proxy. Normal HTTP requests use the original writer.
type sessionWriter struct {
	gin.ResponseWriter
	ctx       context.Context
	sessions  api.Sessions
	sessionID string
	expiresAt time.Time
	tickers   *lifecycle.Tickers
}

func (w *sessionWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := w.ResponseWriter.Hijack()
	if err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithCancel(w.ctx)
	go w.checkSession(ctx, conn, 30*time.Second)
	return &sessionConn{Conn: conn, cancel: cancel}, rw, nil
}

func (w *sessionWriter) checkSession(ctx context.Context, conn net.Conn, interval time.Duration) {
	tick := w.tickers.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.Done():
			_ = conn.Close()
			return
		case <-tick.C:
			if !time.Now().Before(w.expiresAt) {
				_ = conn.Close()
				return
			}
			check, cancel := context.WithTimeout(ctx, interval)
			_, err := w.sessions.ActiveSession(check, w.sessionID)
			cancel()
			if hasAuthCode(err, apperr.AuthenticationRequired) {
				_ = conn.Close()
				return
			}
		}
	}
}

type sessionConn struct {
	net.Conn
	cancel context.CancelFunc
}

func (c *sessionConn) Close() error {
	c.cancel()
	return c.Conn.Close()
}
