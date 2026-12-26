package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"
)

func controlHandler(lifetime context.Context, ready func(context.Context) error, router http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Preserve the router's driver discovery response throughout the drain.
		if r.Method == http.MethodGet && r.URL.Path == "/healthz" {
			router.ServeHTTP(w, r)
			return
		}
		if lifetime.Err() != nil {
			http.Error(w, "draining", http.StatusServiceUnavailable)
			return
		}
		if r.URL.Path == "/readyz" {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			if ready(ctx) != nil || lifetime.Err() != nil {
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		router.ServeHTTP(w, r)
	})
}

// The plain HTTP control listener serves one request per connection at a time.
// StateActive precedes admission. Idle or closed means the response has also
// been flushed. Freeze this set on shutdown so later probes cannot prolong it.
type controlConnections struct {
	mu      sync.Mutex
	active  map[net.Conn]struct{}
	drained chan struct{}
}

func (c *controlConnections) observe(conn net.Conn, state http.ConnState) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch state {
	case http.StateActive:
		if c.drained == nil {
			c.active[conn] = struct{}{}
		}
	case http.StateIdle, http.StateClosed, http.StateHijacked:
		if _, tracked := c.active[conn]; !tracked {
			return
		}
		delete(c.active, conn)
		if c.drained != nil && len(c.active) == 0 {
			close(c.drained)
		}
	}
}

func (c *controlConnections) drain() <-chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.drained != nil {
		return c.drained
	}
	c.drained = make(chan struct{})
	if len(c.active) == 0 {
		close(c.drained)
	}
	return c.drained
}

func serveControl(ctx context.Context, listener net.Listener, handler http.Handler) error {
	return serveControlWithTimeout(ctx, listener, handler, 10*time.Second)
}

func serveControlWithTimeout(ctx context.Context, listener net.Listener, handler http.Handler, timeout time.Duration) error {
	// The signal stops admission. Cancel request contexts only at the deadline,
	// including handlers that have not yet consumed their request body.
	requests, cancelRequests := context.WithCancel(context.WithoutCancel(ctx))
	defer cancelRequests()
	conns := controlConnections{active: make(map[net.Conn]struct{})}
	server := &http.Server{
		Handler:           handler,
		BaseContext:       func(net.Listener) context.Context { return requests },
		ConnState:         conns.observe,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	select {
	case err := <-done:
		_ = server.Close()
		return err
	case <-ctx.Done():
	}
	drain, cancel := context.WithTimeout(requests, timeout)
	defer cancel()
	// Shutdown closes the listener immediately. Keep it serving the probes
	// until admitted requests finish or the original deadline expires.
	select {
	case <-conns.drain():
	case <-drain.Done():
	}
	err := server.Shutdown(drain)
	if err != nil {
		_ = server.Close()
		cancelRequests()
	}
	if serveErr := <-done; !errors.Is(serveErr, http.ErrServerClosed) {
		return serveErr
	}
	return err
}
