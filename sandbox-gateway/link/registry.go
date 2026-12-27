package link

import (
	"context"
	"net/http"
	"sync"

	"github.com/coder/websocket"
	"github.com/libp2p/go-yamux/v5"
)

// Registry holds only local transports. The admission check travels with
// the exact session it protects, even if the slot changes during a lookup.
type Registry struct {
	mu     sync.Mutex
	slots  map[string]*Connection
	closed bool
}

// Connection is one negotiated Runner transport. Its launch may have other
// connections, each with a different ownership check.
type Connection struct {
	closeSocket func() error
	peer        *yamux.Session
	current     func(context.Context) bool
	generation  string
}

func (s *Connection) Close() {
	// Retiring a replaced connection must not wait on a dead peer's close handshake.
	_ = s.closeSocket()
	_ = s.peer.Close()
}

func (s *Connection) Done() <-chan struct{} { return s.peer.CloseChan() }

func (r *Registry) active(ctx context.Context, key string) *Connection {
	r.mu.Lock()
	s := r.slots[key]
	r.mu.Unlock()
	if s == nil || s.peer.IsClosed() || !s.current(ctx) {
		return nil
	}
	// Redis I/O can overlap a local replacement or a shutdown.
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.slots[key] != s || s.peer.IsClosed() {
		return nil
	}
	return s
}

func (r *Registry) Connected(key string) bool {
	return r.Generation(context.Background(), key) != ""
}

func (r *Registry) Generation(ctx context.Context, key string) string {
	if s := r.active(ctx, key); s != nil {
		return s.generation
	}
	return ""
}

// Accept negotiates the authenticated machine transport before the caller
// publishes any route. The caller owns the returned session.
func Accept(w http.ResponseWriter, req *http.Request) *Connection {
	if req.Method != http.MethodGet || req.Header.Get("Origin") != "" || req.Header.Get("Sec-WebSocket-Protocol") != protocol {
		http.Error(w, "invalid link", http.StatusBadRequest)
		return nil
	}
	c, err := websocket.Accept(w, req, &websocket.AcceptOptions{Subprotocols: []string{protocol}})
	if err != nil {
		return nil
	}
	cfg := config()
	cfg.MaxIncomingStreams = 0
	s, err := yamux.Client(websocket.NetConn(req.Context(), c, websocket.MessageBinary), cfg, nil)
	if err != nil {
		_ = c.CloseNow()
		return nil
	}
	return &Connection{peer: s, closeSocket: c.CloseNow}
}

// Install publishes a new session after the caller has acquired ownership.
// Do not hold the registry mutex across network operations.
func (r *Registry) Install(key string, s *Connection, generation string, current func(context.Context) bool) bool {
	if key == "" || s == nil || !validID(generation) || current == nil {
		return false
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return false
	}
	if r.slots == nil {
		r.slots = make(map[string]*Connection)
	}
	old := r.slots[key]
	s.current = current
	s.generation = generation
	r.slots[key] = s
	r.mu.Unlock()
	if old != nil {
		old.Close()
	}
	return true
}

func (r *Registry) Remove(key string, s *Connection) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.slots[key] == s {
		delete(r.slots, key)
	}
}

// Pin the selected connection across the potentially blocking stream open.
// Opening a yamux stream alone does not dispatch a service to the Runner.
func (r *Registry) open(ctx context.Context, key, generation string) (*yamux.Stream, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s := r.active(ctx, key)
	if s == nil {
		// Publication of a Redis lease precedes local installation.
		return nil, ErrOffline
	}
	if s.generation != generation {
		return nil, ErrRelocate
	}
	c, err := s.peer.OpenStream(ctx)
	if err != nil {
		return nil, ErrRelocate
	}
	if r.active(ctx, key) != s {
		_ = c.Close()
		return nil, ErrRelocate
	}
	return c, nil
}

func (r *Registry) Disconnect(key string) {
	r.mu.Lock()
	s := r.slots[key]
	delete(r.slots, key)
	r.mu.Unlock()
	if s != nil {
		s.Close()
	}
}

func (r *Registry) Close() {
	r.mu.Lock()
	r.closed = true
	slots := r.slots
	r.slots = nil
	r.mu.Unlock()
	for _, s := range slots {
		s.Close()
	}
}
