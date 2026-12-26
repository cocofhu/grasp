package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

func localPort(t *testing.T) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l
}

func TestPoolDrain(t *testing.T) {
	if sig := os.Getenv("SBGW_TEST_DOWNLOAD_SIGNAL"); sig != "" {
		testDownloadSignal(t, sig)
		return
	}
	for _, sig := range []string{"SIGTERM", "SIGINT"} {
		t.Run(sig, func(t *testing.T) {
			ctx, stop := context.WithTimeout(t.Context(), 15*time.Second)
			defer stop()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPoolDrain$")
			cmd.Env = append(os.Environ(), "SBGW_TEST_DOWNLOAD_SIGNAL="+sig)
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("pool shutdown: %v\n%s", err, output)
			}
		})
	}
}

func testDownloadSignal(t *testing.T, name string) {
	received := make(chan os.Signal, 1)
	ctx, stop := gatewayLifetime(func(s os.Signal) { received <- s })
	defer stop()
	l, g := localPort(t), localPort(t)
	control, guest := "http://"+l.Addr().String(), "http://"+g.Addr().String()
	entered, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	controlRouter := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	h := controlHandler(ctx, func(context.Context) error { return nil }, controlRouter)
	download := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/active" {
			t.Error("admitted new download")
			return
		}
		close(entered)
		select {
		case <-release:
			w.WriteHeader(http.StatusOK)
		case <-r.Context().Done():
			t.Error("canceled active download")
		}
	})
	done := make(chan error, 1)
	go func() { done <- servePoolListeners(ctx, l, g, h, download, 10*time.Second) }()
	checkControlStatus(t, control, "/readyz", 200)
	go func() {
		defer close(finished)
		checkControlStatus(t, guest, "/active", 200)
	}()
	select {
	case <-entered:
	case <-finished:
		t.Fatal("download not admitted")
	}
	sig := syscall.SIGTERM
	if name == "SIGINT" {
		sig = syscall.SIGINT
	}
	if err := syscall.Kill(os.Getpid(), sig); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-received:
		if got != sig || ctx.Err() != context.Canceled {
			t.Fatalf("got %v, lifetime %v", got, ctx.Err())
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("no %v delivery", sig)
	}
	checkControlStatus(t, control, "/healthz", 200)
	checkControlStatus(t, control, "/readyz", 503)
	checkControlStatus(t, control, "/new", 503)
	checkControlStatus(t, guest, "/new", 503)
	checkControlStatus(t, guest, "/healthz", 503)
	close(release)
	<-finished
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	checkControlClosed(t, l.Addr().String())
	checkControlClosed(t, g.Addr().String())
}

func TestPoolDrainSharedDeadline(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	l, g := localPort(t), localPort(t)
	started, finished := make(chan struct{}, 2), make(chan struct{}, 2)
	clients := make(chan error, 2)
	block := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-r.Context().Done()
		finished <- struct{}{}
	})
	done := make(chan error, 1)
	go func() { done <- servePoolListeners(ctx, l, g, block, block, 500*time.Millisecond) }()
	for _, port := range []net.Listener{l, g} {
		go func() {
			client := http.Client{Timeout: 3 * time.Second}
			resp, err := client.Post("http://"+port.Addr().String()+"/active", "application/json", strings.NewReader("{}"))
			if err == nil {
				_ = resp.Body.Close()
			}
			clients <- err
		}()
	}
	for range 2 {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("no request")
		}
	}
	stop()
	deadline := time.After(900 * time.Millisecond)
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("pool shutdown: %v", err)
		}
	case <-deadline:
		t.Fatal("listeners drained serially")
	}
	for range 2 {
		select {
		case <-finished:
		case <-deadline:
			t.Fatal("requests did not share a deadline")
		}
		if err := <-clients; err == nil {
			t.Error("request completed past the deadline")
		}
	}
	checkControlClosed(t, l.Addr().String())
	checkControlClosed(t, g.Addr().String())
}
