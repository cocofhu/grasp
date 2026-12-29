package browser

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

type fakeResolverSandbox struct {
	fakeSandbox
	addrs map[string]string
	err   error
}

func (d *fakeResolverSandbox) Desktop(context.Context, string) (string, error) {
	return d.addrs["binding"], d.err
}

func (d *fakeResolverSandbox) OpenBrowser(ctx context.Context, name, binding string) (net.Conn, error) {
	if name != "sb" || binding == "" || binding != d.addrs["binding"] {
		return nil, ErrInternalEndpointMissing
	}
	return (&net.Dialer{}).DialContext(ctx, "tcp", d.addrs["browser"])
}

func (d *fakeResolverSandbox) OpenDesktop(ctx context.Context, _ string, binding string) (net.Conn, error) {
	if binding == "" || binding != d.addrs["binding"] {
		return nil, ErrInternalEndpointMissing
	}
	return (&net.Dialer{}).DialContext(ctx, "tcp", d.addrs["stream"])
}

func newResolverService(addrs map[string]string) (*Service, *fakeResolverSandbox) {
	d := &fakeResolverSandbox{addrs: addrs}
	s := New(d, Config{MaxTabs: 4, MaxTabsPerContainer: 1})
	s.readyProbe = func(context.Context, desktopLaunch) bool { return true }
	s.dial = func(context.Context, browserDialer) (Engine, error) {
		return &fakeEngine{name: "sandbox"}, nil
	}
	return s, d
}

func TestOpenInSandboxDialAndTabFailures(t *testing.T) {
	s, _, _ := newFakeService(Config{MaxTabs: 4, MaxTabsPerContainer: 1})
	s.dial = func(context.Context, browserDialer) (Engine, error) {
		return nil, errors.New("dial boom")
	}
	if _, err := s.OpenInSandbox(context.Background(), testViewer("sb"), allowViewer, "http://x/"); err == nil {
		t.Fatal("expected dial failure")
	}

	s2, _, _ := newFakeService(Config{MaxTabs: 4, MaxTabsPerContainer: 1})
	var engines []*fakeEngine
	s2.dial = func(context.Context, browserDialer) (Engine, error) {
		engine := &fakeEngine{failTab: true}
		engines = append(engines, engine)
		return engine, nil
	}
	if _, err := s2.OpenInSandbox(context.Background(), testViewer("sb"), allowViewer, "http://x/"); err == nil {
		t.Fatal("expected permanent NewTab failure")
	}
	if got := s2.Stats(); got.TabCount != 0 || got.ContainerCount != 0 || len(s2.desktops) != 0 {
		t.Fatalf("failed initialization retained desktop resources: %+v", got)
	}
	if len(engines) != 2 || engines[0].closes != 1 || engines[1].closes != 1 {
		t.Fatal("both failed attachments must be released before returning")
	}
	s2.Stop()
	if engines[0].closes != 1 || engines[1].closes != 1 {
		t.Fatal("shutdown closed a failed attachment twice")
	}
}

func TestOpenInSandboxVNCExecFailsStillProbes(t *testing.T) {
	s, d, _ := newFakeService(Config{MaxTabs: 4, MaxTabsPerContainer: 1})
	d.execErr = errors.New("exec failed")
	calls := 0
	s.readyProbe = func(context.Context, desktopLaunch) bool {
		calls++
		return calls >= 3 // first readiness check false, then after exec loop true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	defer s.Stop()
	if _, err := s.OpenInSandbox(ctx, testViewer("sb"), allowViewer, "about:blank"); err != nil {
		t.Fatal(err)
	}
	d.mu.Lock()
	n := len(d.execs)
	d.mu.Unlock()
	if n != 1 {
		t.Fatalf("expected one exec despite error, got %d", n)
	}
}

func TestCloseSessionAndTouchMissing(t *testing.T) {
	s, _, _ := newFakeService(Config{MaxTabs: 4, MaxTabsPerContainer: 1})
	s.CloseSession("missing")
	s.touch("missing")
	sess := open(t, s, "sb-a")
	s.CloseSession(sess.ID)
	select {
	case <-sess.Done():
	default:
		t.Fatal("expected closed")
	}
	if sess.Reason() != "closed" {
		t.Fatalf("reason=%q", sess.Reason())
	}
}

func TestStartStopIdempotent(t *testing.T) {
	s, _, _ := newFakeService(Config{MaxTabs: 4, MaxTabsPerContainer: 1, TabIdleTTL: time.Hour, ContainerIdleTTL: time.Hour})
	s.Start()
	s.Start()
	viewers := []*Session{open(t, s, "sb-a"), open(t, s, "sb-b")}
	var engines []*fakeEngine
	for _, sess := range viewers {
		engines = append(engines, s.containers[sess.container].engine.(*fakeEngine))
	}
	var stops sync.WaitGroup
	for range 4 {
		stops.Go(s.Stop)
	}
	stops.Wait()
	for i, sess := range viewers {
		select {
		case <-sess.Done():
		default:
			t.Fatal("expected shutdown close")
		}
		sess.Close()
		if sess.Reason() != "shutdown" || engines[i].closes != 1 {
			t.Fatalf("reason=%q, disconnects=%d", sess.Reason(), engines[i].closes)
		}
	}
	if got := s.Stats(); got.TabCount != 0 || got.ContainerCount != 0 || len(s.desktops) != 0 {
		t.Fatalf("shutdown retained desktop resources: %+v", got)
	}
}

func TestStopDrainsDesktopWork(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, sb, _ := newFakeService(Config{MaxTabs: 4, MaxTabsPerContainer: 1})
		s.Start()
		s.ShowPreviewOnDesktop("", 3080, "/")
		s.ShowPreviewOnDesktop("ignored", 0, "/")
		s.ShowPreviewOnDesktop("app", 3080, "/app/a%2Fb?tag=x&tag=y")
		synctest.Wait()
		if len(s.desktops) != 1 || s.desktops["app"] == nil || s.desktops["app"].page.(*fakePage).url != "http://127.0.0.1:3080/app/a%2Fb?tag=x&tag=y" {
			t.Fatalf("desktop target: %v", s.desktops)
		}
		engine := s.containers["app"].engine.(*fakeEngine)

		// Stop during both the asynchronous tool callback and a viewer's probe.
		entered := make(chan struct{}, 2)
		s.readyProbe = func(ctx context.Context, _ desktopLaunch) bool {
			entered <- struct{}{}
			<-ctx.Done()
			return false
		}
		s.ShowPreviewOnDesktop("pending", 3080, "/")
		result := make(chan error, 1)
		go func() {
			_, err := s.OpenInSandbox(t.Context(), testViewer("viewer"), allowViewer, "about:blank")
			result <- err
		}()
		<-entered
		<-entered
		s.Stop()
		if err := <-result; !errors.Is(err, context.Canceled) {
			t.Fatalf("viewer error: %v", err)
		}
		s.Start()
		s.ShowPreviewOnDesktop("late", 3080, "/")
		synctest.Wait()
		if engine.closes != 1 || len(entered) != 0 || len(sb.execs) != 0 || s.Stats().ContainerCount != 0 {
			t.Fatal("desktop work survived or resumed after shutdown")
		}
	})
}

func TestResolveDesktopRejectsUnboundPublishedEndpoints(t *testing.T) {
	for _, addr := range []string{"", "203.0.113.9:9222", "localhost", "localhost:0", "localhost:65536", "[::1]:abc"} {
		s, _ := newResolverService(map[string]string{"cdp": addr, "session": "203.0.113.9:8765", "novnc": "203.0.113.9:6080"})
		got, err := s.resolveDesktop(t.Context(), "sb")
		if !errors.Is(err, ErrInternalEndpointMissing) || got != (desktopLaunch{}) {
			t.Fatalf("published or invalid %q: %+v %v", addr, got, err)
		}
		if _, err := s.OpenInSandbox(t.Context(), testViewer("sb"), allowViewer, "http://127.0.0.1:3000/"); !errors.Is(err, ErrInternalEndpointMissing) {
			t.Fatalf("OpenInSandbox should fail closed, got %v", err)
		}
	}
	for _, addr := range []string{"10.88.0.12:16080", "10.88.0.12", ""} {
		s, _ := newResolverService(map[string]string{"cdp": "10.88.0.12:9222", "novnc": addr})
		if _, err := s.OpenInSandbox(t.Context(), testViewer("sb"), allowViewer, "about:blank"); !errors.Is(err, ErrInternalEndpointMissing) {
			t.Fatalf("unbound novnc %q accepted: %v", addr, err)
		}
	}
}

func TestResolveDesktopUsesOnlyTheBinding(t *testing.T) {
	for _, cdp := range []string{"sbx-m1.sandboxes.svc.cluster.local:9222", "10.88.0.12:9222"} {
		s, _ := newResolverService(map[string]string{"cdp": cdp, "binding": "test", "novnc": "203.0.113.9:6080"})
		got, err := s.resolveDesktop(t.Context(), "sb")
		if err != nil || got != (desktopLaunch{name: "sb", binding: "test"}) {
			t.Fatalf("launch=%+v err=%v", got, err)
		}
	}
}
