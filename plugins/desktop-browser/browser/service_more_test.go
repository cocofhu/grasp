package browser

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSessionPageTouchAndStart(t *testing.T) {
	s, _, _ := newFakeService(Config{MaxTabs: 4, MaxTabsPerContainer: 1})
	s.Start()
	t.Cleanup(s.Stop)

	sess, err := s.OpenInSandbox(context.Background(), testViewer("sb-touch"), allowViewer, "http://127.0.0.1:3000/")
	if err != nil {
		t.Fatal(err)
	}
	if sess.Page() == nil {
		t.Fatal("Page nil")
	}
	sess.Touch()
	stats := s.Stats()
	if stats.TabCount < 1 {
		t.Fatalf("stats: %+v", stats)
	}
	sess.Close()
}

func TestOpenInSandboxVNCAlreadyReady(t *testing.T) {
	s, d, _ := newFakeService(Config{MaxTabs: 4, MaxTabsPerContainer: 1})
	defer s.Stop()
	if _, err := s.OpenInSandbox(t.Context(), testViewer("sb"), allowViewer, "about:blank"); err != nil {
		t.Fatal(err)
	}
	d.mu.Lock()
	n := len(d.execs)
	d.mu.Unlock()
	if n != 0 {
		t.Fatalf("ready probe should skip exec, got %d", n)
	}
}

func TestOpenInSandboxVNCStartsThenReady(t *testing.T) {
	s, d, _ := newFakeService(Config{MaxTabs: 4, MaxTabsPerContainer: 1})
	calls := 0
	s.readyProbe = func(context.Context, desktopLaunch) bool {
		calls++
		return calls >= 2
	}
	defer s.Stop()
	if _, err := s.OpenInSandbox(t.Context(), testViewer("sb"), allowViewer, "about:blank"); err != nil {
		t.Fatal(err)
	}
	d.mu.Lock()
	n := len(d.execs)
	d.mu.Unlock()
	if n != 1 {
		t.Fatalf("expected one vnc-preview exec, got %d", n)
	}
}

func TestOpenInSandboxVNCTimeout(t *testing.T) {
	s, _, _ := newFakeService(Config{MaxTabs: 4, MaxTabsPerContainer: 1})
	s.readyProbe = func(context.Context, desktopLaunch) bool { return false }
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	defer s.Stop()
	if viewer, err := s.OpenInSandbox(ctx, testViewer("sb"), allowViewer, "about:blank"); viewer != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("opened a desktop before readiness: %v %v", viewer, err)
	}
}

func TestProbeVNCReadyAgainstLocalServer(t *testing.T) {
	// CDP JSON endpoints
	mux := http.NewServeMux()
	mux.HandleFunc("/json/version", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"Browser":"x"}`))
	})
	mux.HandleFunc("/json/new", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"tab1"}`))
	})
	mux.HandleFunc("/json/close/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	cdp := httptest.NewServer(mux)
	t.Cleanup(cdp.Close)

	addr := cdp.Listener.Addr().String()
	s, _ := newResolverService(map[string]string{"browser": addr, "stream": addr, "binding": "test"})
	if s.probeVNCReady(t.Context(), desktopLaunch{name: "sb", binding: "test"}) {
		t.Fatal("a version response without a debugger websocket passed the probe")
	}

}

func TestOpenInSandboxMissingArgs(t *testing.T) {
	s, _, _ := newFakeService(Config{})
	if _, err := s.OpenInSandbox(context.Background(), testViewer(""), allowViewer, "http://x/"); err == nil {
		t.Fatal("empty name should fail")
	}
	if _, err := s.OpenInSandbox(context.Background(), testViewer("sb"), nil, "http://x/"); err == nil {
		t.Fatal("missing viewer authorization should fail")
	}
}

func TestSetReadyProbeOverride(t *testing.T) {
	s, d, _ := newFakeService(Config{MaxTabs: 4, MaxTabsPerContainer: 1})
	called := 0
	s.readyProbe = func(context.Context, desktopLaunch) bool {
		called++
		return true
	}
	defer s.Stop()
	if _, err := s.OpenInSandbox(t.Context(), testViewer("sb"), allowViewer, "about:blank"); err != nil {
		t.Fatal(err)
	}
	if called == 0 {
		t.Fatal("custom probe not used")
	}
	d.mu.Lock()
	n := len(d.execs)
	d.mu.Unlock()
	if n != 0 {
		t.Fatalf("ready should skip exec, got %d", n)
	}
	s.readyProbe = s.probeVNCReady // restore default
}
