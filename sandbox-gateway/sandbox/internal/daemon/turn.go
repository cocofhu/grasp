package daemon

import (
	"context"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"backend/internal/projectchat"

	"github.com/cocofhu/grasp/link"
)

// A turn owns exactly one upgraded stream. Run the authenticated project
// handler on that stream so the WSS operation cannot be lost on a local dial.
func (r *runtime) turn(ctx context.Context, operation string, conn net.Conn) {
	done := make(chan struct{})
	finish := sync.OnceFunc(func() { close(done) })
	var hijacked atomic.Bool
	handler := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		// net/http owns non-upgraded responses until it has flushed them.
		// Once hijacked, the handler owns the connection instead.
		defer func() {
			if hijacked.Load() {
				finish()
			}
		}()
		if !turnPath(req.URL.Path) || req.URL.Query().Get("operation") != operation || req.Method != http.MethodGet {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		req = projectchat.ReceivePlatform(req)
		if req == nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		r.api.ServeHTTP(w, req)
	})
	server := http.Server{Handler: handler, ReadHeaderTimeout: 15 * time.Second,
		BaseContext: func(net.Listener) context.Context { return ctx },
		ConnState: func(_ net.Conn, state http.ConnState) {
			if state == http.StateHijacked {
				hijacked.Store(true)
			}
			if state == http.StateClosed {
				finish()
			}
		},
	}
	server.SetKeepAlivesEnabled(false)
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	_ = server.Serve(&turnListener{conn: conn})
	<-done
}

func turnPath(path string) bool { return path == link.TurnStartPath || path == link.TurnObservePath }

type turnListener struct {
	conn  net.Conn
	taken bool
}

func (l *turnListener) Addr() net.Addr { return l.conn.LocalAddr() }
func (l *turnListener) Close() error   { return nil }
func (l *turnListener) Accept() (net.Conn, error) {
	if l.taken {
		return nil, net.ErrClosed
	}
	l.taken = true
	return l.conn, nil
}
