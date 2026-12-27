package link

import (
	"context"
	"net"
	"net/http"
	"sync"

	"github.com/coder/websocket"
	"github.com/libp2p/go-yamux/v5"
)

// Registry belongs to one Gateway replica. A key must already be authorized
// and include the pool and allocation identity. Never use a user-supplied URL.
type Registry struct {
	mu     sync.Mutex
	slots  map[string]*yamux.Session
	closed bool
}

func (r *Registry) Connected(key string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.slots[key]
	return s != nil && !s.IsClosed()
}

// Serve accepts an authenticated machine link. Browser credentials or a
// cross-site WebSocket request can never upgrade it.
func (r *Registry) Serve(w http.ResponseWriter, req *http.Request, key string) {
	if key == "" || req.Method != http.MethodGet || req.Header.Get("Origin") != "" || req.Header.Get("Sec-WebSocket-Protocol") != protocol {
		http.Error(w, "invalid link", http.StatusBadRequest)
		return
	}
	c, err := websocket.Accept(w, req, &websocket.AcceptOptions{Subprotocols: []string{protocol}})
	if err != nil {
		return
	}
	defer func() { _ = c.CloseNow() }()
	cfg := config()
	cfg.MaxIncomingStreams = 0
	s, err := yamux.Client(websocket.NetConn(req.Context(), c, websocket.MessageBinary), cfg, nil)
	if err != nil {
		return
	}
	defer func() { _ = s.Close() }()
	if !r.install(key, s) {
		return
	}
	defer r.remove(key, s)
	select {
	case <-s.CloseChan():
	case <-req.Context().Done():
	}
}

func (r *Registry) install(key string, s *yamux.Session) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return false
	}
	if r.slots == nil {
		r.slots = make(map[string]*yamux.Session)
	}
	// Do not evict a live peer on duplicate registration. Reconnecting agents
	// retry once liveness detection retires their previous session.
	if old := r.slots[key]; old != nil && !old.IsClosed() {
		return false
	}
	r.slots[key] = s
	return true
}

func (r *Registry) remove(key string, s *yamux.Session) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.slots[key] == s {
		delete(r.slots, key)
	}
}

// Open never falls back to a saved address or another allocation.
func (r *Registry) Open(ctx context.Context, key string) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.Lock()
	s := r.slots[key]
	r.mu.Unlock()
	if s == nil || s.IsClosed() {
		return nil, ErrOffline
	}
	return s.Open(ctx)
}

func (r *Registry) Disconnect(key string) {
	r.mu.Lock()
	s := r.slots[key]
	delete(r.slots, key)
	r.mu.Unlock()
	if s != nil {
		_ = s.Close()
	}
}

func (r *Registry) Close() {
	r.mu.Lock()
	r.closed = true
	slots := r.slots
	r.slots = nil
	r.mu.Unlock()
	for _, s := range slots {
		_ = s.Close()
	}
}
