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

// Both plain HTTP listeners serve one request per connection at a time.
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

func servePool(ctx context.Context, controlAddr, guestAddr string, control, download http.Handler) error {
	listener, err := net.Listen("tcp", controlAddr)
	if err != nil {
		return err
	}
	guest, err := net.Listen("tcp", guestAddr)
	if err != nil {
		_ = listener.Close()
		return err
	}
	return servePoolListeners(ctx, listener, guest, control, download, 10*time.Second)
}

func servePoolListeners(ctx context.Context, listener, guest net.Listener, control, download http.Handler, timeout time.Duration) error {
	guestHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ctx.Err() != nil {
			http.Error(w, "draining", http.StatusServiceUnavailable)
			return
		}
		download.ServeHTTP(w, r)
	})
	return serveListeners(ctx, timeout, endpoint{listener, control}, endpoint{guest, guestHandler})
}

type endpoint struct {
	listener net.Listener
	handler  http.Handler
}

func serveListeners(ctx context.Context, timeout time.Duration, endpoints ...endpoint) error {
	// Freeze both listeners together. An idle control socket must still
	// answer probes while the guest listener finishes a download.
	requests, cancelRequests := context.WithCancel(context.WithoutCancel(ctx))
	defer cancelRequests()
	conns := controlConnections{active: make(map[net.Conn]struct{})}
	servers := make([]*http.Server, 0, len(endpoints))
	done := make(chan error, len(endpoints))
	for _, e := range endpoints {
		server := &http.Server{
			Handler:           e.handler,
			BaseContext:       func(net.Listener) context.Context { return requests },
			ConnState:         conns.observe,
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       60 * time.Second,
		}
		servers = append(servers, server)
		go func() { done <- server.Serve(e.listener) }()
	}
	select {
	case err := <-done:
		for _, server := range servers {
			_ = server.Close()
		}
		return err
	case <-ctx.Done():
	}
	drain, cancel := context.WithTimeout(requests, timeout)
	defer cancel()
	select {
	case <-conns.drain():
	case <-drain.Done():
	}
	// Use one absolute deadline for both servers. Close unresponsive
	// connections before canceling their shared request context.
	var result error
	for _, server := range servers {
		if err := server.Shutdown(drain); err != nil {
			_ = server.Close()
			result = errors.Join(result, err)
		}
	}
	for range servers {
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			result = errors.Join(result, err)
		}
	}
	return result
}
