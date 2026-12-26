package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func checkControlStatus(t *testing.T, origin, path string, want int) {
	t.Helper()
	// Each check must prove a fresh connection can reach the listener.
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 2 * time.Second}
	resp, err := client.Get(origin + path)
	if err != nil {
		t.Error(err)
		return
	}
	_ = resp.Body.Close()
	if resp.StatusCode != want {
		t.Errorf("GET %s: %d, want %d", path, resp.StatusCode, want)
	}
}

func checkControlClosed(t *testing.T, addr string) {
	t.Helper()
	if c, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		_ = c.Close()
		t.Fatal("control listener still accepts connections")
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("control port not released: %v", err)
	}
	_ = l.Close()
}

func TestControlShutdownFinishesInflightRequest(t *testing.T) {
	// Deliver real signals only in a dedicated process, never to the test runner.
	if first := os.Getenv("SBGW_TEST_FIRST_SIGNAL"); first != "" {
		testControlSignals(t, first)
		return
	}
	for _, first := range []string{"SIGTERM", "SIGINT"} {
		t.Run(first, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestControlShutdownFinishesInflightRequest$")
			cmd.Env = append(os.Environ(), "SBGW_TEST_FIRST_SIGNAL="+first)
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("control shutdown: %v\n%s", err, output)
			}
		})
	}
}

func testControlSignals(t *testing.T, first string) {
	// Observe the production receiver. A separate signal.Notify subscription
	// could mask a premature return to the default signal behavior.
	received := make(chan os.Signal, 3)
	ctx, stop := gatewayLifetime(func(sig os.Signal) { received <- sig })
	defer stop()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	origin := "http://" + l.Addr().String()
	entered, release := make(chan struct{}), make(chan struct{})
	var dispatched atomic.Int32
	router := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			w.WriteHeader(http.StatusOK)
			return
		}
		if dispatched.Add(1) == 1 {
			close(entered)
			select {
			case <-release:
			case <-r.Context().Done():
				t.Error("interrupted in-flight request")
				return
			}
		}
		w.WriteHeader(http.StatusNoContent)
	})
	h := controlHandler(ctx, func(context.Context) error { return nil }, router)
	done := make(chan error, 1)
	go func() { done <- serveListeners(ctx, 10*time.Second, endpoint{l, h}) }()
	checkControlStatus(t, origin, "/healthz", 200)
	checkControlStatus(t, origin, "/readyz", 200)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		checkControlStatus(t, origin, "/active", 204)
	}()
	select {
	case <-entered:
	case <-finished:
		t.Fatal("request did not reach the handler")
	}
	a, b := syscall.SIGTERM, syscall.SIGINT
	if first == "SIGINT" {
		a, b = b, a
	}
	for _, sig := range []syscall.Signal{a, a, b} {
		if err := syscall.Kill(os.Getpid(), sig); err != nil {
			t.Fatal(err)
		}
		// Done stays closed after the first signal. Wait for this delivery
		// before probing or letting the child unregister its handlers.
		select {
		case got := <-received:
			if got != sig || ctx.Err() != context.Canceled {
				t.Fatalf("got %v with lifetime %v, want %v and cancellation", got, ctx.Err(), sig)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("did not receive %v", sig)
		}
		checkControlStatus(t, origin, "/readyz", 503)
		checkControlStatus(t, origin, "/healthz", 200)
		checkControlStatus(t, origin, "/new", 503)
	}
	if dispatched.Load() != 1 {
		t.Fatal("new request entered the business handler")
	}
	close(release)
	<-finished
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	checkControlClosed(t, l.Addr().String())
}

func TestControlDrainTimeoutReleasesConnections(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	finished := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// An unread body prevents the HTTP server's background read from
		// detecting a disconnect. The deadline must still cancel this handler.
		stop()
		<-r.Context().Done()
		close(finished)
	})
	done := make(chan error, 1)
	go func() { done <- serveListeners(ctx, 100*time.Millisecond, endpoint{l, handler}) }()
	client := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Post("http://"+l.Addr().String()+"/active", "application/json", strings.NewReader("{}"))
	if err == nil {
		_ = resp.Body.Close()
		t.Fatal("timed out request got a response")
	}
	if !errors.Is(err, io.EOF) && !errors.Is(err, syscall.ECONNRESET) {
		t.Fatalf("expected server to close the connection: %v", err)
	}
	if err := <-done; !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("drain: %v", err)
	}
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("handler was not canceled")
	}
	checkControlClosed(t, l.Addr().String())
}
