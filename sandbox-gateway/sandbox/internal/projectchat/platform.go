package projectchat

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/cocofhu/grasp/link"
)

// The supervisor consumes both headers on the private Turn stream. A Worker
// and its provider must never receive the platform credential in a proxy request.
const (
	platformEndpoint      = "X-Grasp-Platform-Endpoint"
	platformAuthorization = "X-Grasp-Platform-Authorization"
)

type platformKey struct{}
type turnAccess struct {
	operation     string
	endpoint      string
	authorization string
	epoch         int64
}

func (turnAccess) String() string   { return "[redacted]" }
func (turnAccess) GoString() string { return "[redacted]" }

// ReceivePlatform runs before any HTTP logging, middleware or Worker proxy.
// Only the daemon handling a private operation-bound link calls it.
func ReceivePlatform(r *http.Request) *http.Request {
	endpoint, auth := r.Header.Get(platformEndpoint), r.Header.Get(platformAuthorization)
	duplicate := len(r.Header.Values(platformAuthorization)) > 1 || len(r.Header.Values(platformEndpoint)) > 1
	r.Header.Del(platformEndpoint)
	r.Header.Del(platformAuthorization)
	if r.URL.Path != link.TurnStartPath {
		return r
	}
	op := r.URL.Query().Get("operation")
	epoch, err := strconv.ParseInt(r.URL.Query().Get("epoch"), 10, 64)
	if err != nil || epoch <= 0 || !link.IsTurnOperation(op) {
		return nil
	}
	if duplicate {
		return nil
	}
	if !validGrant(endpoint, auth) || (auth != "" && (r.URL.Query().Get("chat") == "" || r.Header.Get(generationHeader) == "")) {
		return nil
	}
	grant := turnAccess{operation: op, epoch: epoch, endpoint: endpoint, authorization: auth}
	return r.WithContext(context.WithValue(r.Context(), platformKey{}, grant))
}

func validGrant(endpoint, auth string) bool {
	if auth == "" && endpoint == "" {
		return true
	}
	u, err := url.Parse(endpoint)
	return err == nil && u.User == nil && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https") && u.RawQuery == "" && u.Fragment == "" &&
		strings.HasPrefix(auth, "Bearer ") && strings.TrimSpace(strings.TrimPrefix(auth, "Bearer ")) != ""
}

// One slot per original Worker survives observer disconnects. A subsequent
// operation (including one without tools) fences late arrivals from its predecessor.
type platformSlot struct {
	mu      sync.Mutex
	current turnAccess
	active  *platformTurn
	// A CLI can open stdio for discovery before the first start. All pipes
	// from that lifetime expire together, including ones that never sent a call.
	lifetime uint64
	closed   bool
}

func (s *platformSlot) bind(r *http.Request) bool {
	grant, ok := r.Context().Value(platformKey{}).(turnAccess)
	if !ok {
		return true
	}
	return s.bindGrant(grant)
}

func (s *platformSlot) bindGrant(grant turnAccess) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	if grant.epoch <= s.current.epoch {
		return grant == s.current
	}
	s.revoke()
	s.current = grant
	return true
}

func (s *platformSlot) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revoke()
	s.current = turnAccess{}
	s.closed = true
}

// platformTurn is immutable. Each request keeps its original turn while
// parsing, in flight and waiting to write a reply to a long-lived client.
type platformTurn struct {
	native   bool
	access   turnAccess
	lifetime uint64
	ctx      context.Context
	cancel   context.CancelFunc
}

func (platformTurn) String() string   { return "[redacted]" }
func (platformTurn) GoString() string { return "[redacted]" }

func (s *platformSlot) begin(operation string, native bool) *platformTurn {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active != nil || s.current.operation != operation || s.current.authorization == "" {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.active = &platformTurn{native: native, access: s.current, lifetime: s.lifetime, ctx: ctx, cancel: cancel}
	return s.active
}

func (s *platformSlot) pin() *platformTurn {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active
}

func (s *platformSlot) end(turn *platformTurn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active == turn {
		s.revoke()
	}
}

// Called under mu. Keep the fence so replay cannot resurrect a finished turn.
func (s *platformSlot) revoke() {
	if s.current.operation != "" {
		s.lifetime++
	}
	if s.active != nil {
		s.active.cancel()
		s.active = nil
	}
	s.current = turnAccess{epoch: s.current.epoch}
}
