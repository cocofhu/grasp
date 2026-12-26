package browser

import (
	"context"
	"errors"
	"fmt"
	"strings"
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

func (d *fakeResolverSandbox) EndpointAddr(_ context.Context, _, key string) (string, error) {
	if d.err != nil {
		return "", d.err
	}
	if addr, ok := d.addrs[key]; ok && strings.TrimSpace(addr) != "" {
		return addr, nil
	}
	return "", fmt.Errorf("no %q endpoint", key)
}

func newResolverService(addrs map[string]string) (*Service, *fakeResolverSandbox) {
	d := &fakeResolverSandbox{addrs: addrs}
	s := New(d, Config{MaxTabs: 4, MaxTabsPerContainer: 1})
	s.readyProbe = func(context.Context, string, string) bool { return true }
	s.dial = func(context.Context, string) (Engine, error) {
		return &fakeEngine{name: "sandbox"}, nil
	}
	return s, d
}

func TestOpenInSandboxDialAndTabFailures(t *testing.T) {
	s, _, _ := newFakeService(Config{MaxTabs: 4, MaxTabsPerContainer: 1})
	s.dial = func(context.Context, string) (Engine, error) {
		return nil, errors.New("dial boom")
	}
	if _, err := s.OpenInSandbox(context.Background(), "sb", "10.0.0.1", "http://x/"); err == nil {
		t.Fatal("expected dial failure")
	}

	s2, _, _ := newFakeService(Config{MaxTabs: 4, MaxTabsPerContainer: 1})
	var engines []*fakeEngine
	s2.dial = func(context.Context, string) (Engine, error) {
		engine := &fakeEngine{failTab: true}
		engines = append(engines, engine)
		return engine, nil
	}
	if _, err := s2.OpenInSandbox(context.Background(), "sb", "10.0.0.1", "http://x/"); err == nil {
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

func TestEnsureSandboxVNCExecFailsStillProbes(t *testing.T) {
	s, d, _ := newFakeService(Config{})
	d.execErr = errors.New("exec failed")
	calls := 0
	s.readyProbe = func(context.Context, string, string) bool {
		calls++
		return calls >= 3 // first Ensure check false, then after exec loop true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := s.EnsureSandboxVNC(ctx, "sb", "10.0.0.1"); err != nil {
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
		s.SetReadyProbe(func(ctx context.Context, _, _ string) bool {
			entered <- struct{}{}
			<-ctx.Done()
			return false
		})
		s.ShowPreviewOnDesktop("pending", 3080, "/")
		result := make(chan error, 1)
		go func() {
			_, err := s.OpenInSandbox(t.Context(), "viewer", "10.0.0.9", "about:blank")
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

func TestResolvePreviewEndpointsMissingNamedDoesNotDialLB(t *testing.T) {
	s, _ := newResolverService(map[string]string{
		"session": "203.0.113.9:8765",
	})
	cdp, novnc, err := s.resolvePreviewEndpoints(context.Background(), "sb", "203.0.113.9")
	if !errors.Is(err, ErrInternalEndpointMissing) {
		t.Fatalf("want ErrInternalEndpointMissing, got cdp=%q novnc=%q err=%v", cdp, novnc, err)
	}
	if strings.Contains(cdp, "203.0.113.9:9222") || strings.Contains(novnc, "203.0.113.9:6080") ||
		cdp == "203.0.113.9:9222" || novnc == "203.0.113.9:6080" {
		t.Fatalf("must not fall back to LB_IP:9222/6080: cdp=%q novnc=%q", cdp, novnc)
	}
	if _, err := s.OpenInSandbox(context.Background(), "sb", "203.0.113.9", "http://127.0.0.1:3000/"); !errors.Is(err, ErrInternalEndpointMissing) {
		t.Fatalf("OpenInSandbox should fail closed, got %v", err)
	}
}

func TestResolvePreviewEndpointsRejectsPublishSurface(t *testing.T) {
	s, _ := newResolverService(map[string]string{
		"cdp":   "203.0.113.9:9222",
		"novnc": "203.0.113.9:6080",
	})
	cdp, novnc, err := s.resolvePreviewEndpoints(context.Background(), "sb", "203.0.113.9")
	if !errors.Is(err, ErrInternalEndpointMissing) {
		t.Fatalf("LB-published cdp/novnc must fail closed, got cdp=%q novnc=%q err=%v", cdp, novnc, err)
	}
}

func TestResolvePreviewEndpointsUsesClusterDNS(t *testing.T) {
	wantCDP := "sbx-m1.sandboxes.svc.cluster.local:9222"
	wantVNC := "sbx-m1.sandboxes.svc.cluster.local:6080"
	s, _ := newResolverService(map[string]string{
		"cdp":   wantCDP,
		"novnc": wantVNC,
	})
	cdp, novnc, err := s.resolvePreviewEndpoints(context.Background(), "sb", "203.0.113.9")
	if err != nil {
		t.Fatal(err)
	}
	if cdp != wantCDP || novnc != wantVNC {
		t.Fatalf("cdp=%q novnc=%q", cdp, novnc)
	}
}

func TestAudioWebSocketURL(t *testing.T) {
	s, _ := newResolverService(map[string]string{
		"cdp":   "10.88.0.12:9222",
		"novnc": "10.88.0.12:16080",
	})
	if u, err := s.AudioWebSocketURL(context.Background(), "sb", "10.1.2.3"); err != nil || u != "ws://10.88.0.12:16080/audio" {
		t.Fatalf("url=%q err=%v", u, err)
	}

	bare, _ := newResolverService(map[string]string{"cdp": "10.88.0.12:9222", "novnc": "10.88.0.12"})
	if u, err := bare.AudioWebSocketURL(context.Background(), "sb", "10.1.2.3"); !errors.Is(err, ErrInternalEndpointMissing) || u != "" {
		t.Fatalf("bare host url=%q err=%v", u, err)
	}

	missing, _ := newResolverService(map[string]string{"session": "203.0.113.9:8765"})
	if _, err := missing.AudioWebSocketURL(context.Background(), "sb", "203.0.113.9"); !errors.Is(err, ErrInternalEndpointMissing) {
		t.Fatalf("missing novnc must fail closed, got %v", err)
	}

	for _, addr := range []string{"localhost", "localhost:0", "localhost:65536", "[::1]:abc"} {
		invalid, _ := newResolverService(map[string]string{"cdp": addr, "novnc": "127.0.0.1:16080"})
		if err := invalid.EnsureSandboxVNC(t.Context(), "sb", "10.1.2.3"); !errors.Is(err, ErrInternalEndpointMissing) {
			t.Fatalf("invalid endpoint %q accepted: %v", addr, err)
		}
	}

}

func TestResolvePreviewEndpointsUsesSessionHost(t *testing.T) {
	s, _ := newResolverService(map[string]string{
		"cdp":   "10.88.0.12:9222",
		"novnc": "10.88.0.12:6080",
	})
	cdp, novnc, err := s.resolvePreviewEndpoints(context.Background(), "sb", "10.1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	if cdp != "10.88.0.12:9222" || novnc != "10.88.0.12:6080" {
		t.Fatalf("cdp=%q novnc=%q", cdp, novnc)
	}
}
