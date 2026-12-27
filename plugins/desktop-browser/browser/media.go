package browser

import (
	"context"
	"errors"
	"net"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// Viewer ties a media pair to the authorized resident and account. The
// pool-qualified instance and launch come from the session itself.
type Viewer struct {
	SandboxID uint
	Name      string
	User      string
}

const audioPath = "/audio"

var ErrViewerClosed = errors.New("desktop viewer unavailable")

// OpenScreen publishes the viewer for sound only after the RFB upgrade.
func (se *Session) OpenScreen(ctx context.Context, viewer Viewer) (*websocket.Conn, error) {
	if viewer.Name != se.container || viewer.SandboxID == 0 || viewer.User == "" {
		return nil, ErrViewerClosed
	}
	ws, err := se.dialMedia(ctx, "/")
	if err != nil {
		return nil, err
	}
	s := se.svc
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessions[se.ID] != se || se.viewer.Name != "" || s.ctx.Err() != nil {
		_ = ws.Close()
		return nil, ErrViewerClosed
	}
	se.viewer = viewer
	return ws, nil
}

// audioSession only accepts the handle issued by this viewer's screen.
// A detached tab cannot follow a later viewer, even on the same launch.
func (s *Service) audioSession(id string, viewer Viewer) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	se := s.sessions[id]
	if se == nil || viewer.Name == "" || se.viewer != viewer || s.ctx.Err() != nil {
		return nil, ErrViewerClosed
	}
	return se, nil
}

// OpenAudio joins an already established screen and never starts the desktop.
func (s *Service) OpenAudio(ctx context.Context, id string, viewer Viewer) (*websocket.Conn, error) {
	se, err := s.audioSession(id, viewer)
	if err != nil {
		return nil, err
	}
	return se.dialMedia(ctx, audioPath)
}

type mediaConn struct {
	net.Conn
	close func() error
	stop  func() bool
}

func (c *mediaConn) Close() error {
	c.stop()
	return c.close()
}

// Each WebSocket consumes a fresh named stream. Neither the HTTP Host nor
// a request parameter chooses a destination. Cancellation must interrupt a
// blocked upgrade even after the underlying stream has been handed over.
func (se *Session) dialMedia(ctx context.Context, path string) (*websocket.Conn, error) {
	if se.life.Err() != nil || !se.svc.begin() {
		return nil, ErrViewerClosed
	}
	defer se.svc.work.Done()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	stopViewer := context.AfterFunc(se.life, cancel)
	defer stopViewer()
	stopService := context.AfterFunc(se.svc.ctx, cancel)
	defer stopService()
	launch := se.launch
	// A fresh observation may retire this launch. Never borrow its
	// replacement to open sound on a screen that is still draining.
	if path == audioPath {
		_, binding, err := se.svc.sbx.Desktop(ctx, launch.name)
		if err != nil {
			return nil, err
		}
		if binding != launch.binding {
			se.svc.endSession(se.ID, "gateway")
			return nil, ErrViewerClosed
		}
	}
	raw, err := se.svc.sbx.OpenDesktop(ctx, launch.name, launch.binding)
	if err != nil {
		return nil, err
	}
	stream := &mediaConn{Conn: raw, close: sync.OnceValue(raw.Close)}
	stream.stop = context.AfterFunc(se.life, func() { _ = stream.close() })
	interrupt := context.AfterFunc(ctx, func() { _ = stream.Close() })
	dialer := websocket.Dialer{NetDialContext: func(context.Context, string, string) (net.Conn, error) { return stream, nil }}
	ws, _, err := dialer.DialContext(ctx, "ws://desktop.invalid"+path, nil)
	interrupted := !interrupt()
	if err != nil {
		_ = stream.Close()
		return nil, err
	}
	if interrupted || ctx.Err() != nil || se.life.Err() != nil || se.svc.ctx.Err() != nil {
		_ = ws.Close()
		return nil, ErrViewerClosed
	}
	return ws, nil
}
