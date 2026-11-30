package auth

import (
	"bufio"
	"context"
	"net"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

func (s *Service) bindSession(c *gin.Context, sess *models.Session) {
	c.Set("auth_session", sess)
	c.Set("auth_username", sess.Username)
	if !websocket.IsWebSocketUpgrade(c.Request) {
		return
	}
	if _, ok := c.Writer.(*sessionWriter); ok {
		return
	}
	c.Writer = &sessionWriter{ResponseWriter: c.Writer, ctx: c.Request.Context(), service: s, token: sess.ID}
}

// Wrapping the hijack covers Gorilla handlers and WebSockets forwarded by
// net/http's reverse proxy. Normal HTTP requests use the original writer.
type sessionWriter struct {
	gin.ResponseWriter
	ctx     context.Context
	service *Service
	token   string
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
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			check, cancel := context.WithTimeout(ctx, interval)
			_, err := validateSession(w.service.db.WithContext(check), w.token)
			cancel()
			if err != nil {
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
