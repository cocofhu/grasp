package browser

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// Keep the sandbox name unchanged across launches.
type markerDesktop struct {
	fakeSandbox
	launch atomic.Pointer[markerLaunch]
	opens  atomic.Int32
}
type markerLaunch struct{ binding, addr string }

func (m *markerDesktop) Desktop(context.Context, string) (string, error) {
	return m.launch.Load().binding, nil
}

func (m *markerDesktop) OpenDesktop(ctx context.Context, name, binding string) (net.Conn, error) {
	current := m.launch.Load()
	m.opens.Add(1)
	if current.binding != binding || name != "guest" {
		return nil, ErrViewerClosed
	}
	return (&net.Dialer{}).DialContext(ctx, "tcp", current.addr)
}

func markerService(t *testing.T) (*Service, *markerDesktop) {
	t.Helper()
	m := new(markerDesktop)
	s := New(m, Config{MaxTabs: 3, MaxTabsPerContainer: 1})
	s.readyProbe = func(context.Context, desktopLaunch) bool { return true }
	s.dial = func(context.Context, browserDialer) (Engine, error) { return &fakeEngine{}, nil }
	t.Cleanup(s.Stop)
	return s, m
}

func desktopMarker(t *testing.T, name string) *markerLaunch {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "desktop.invalid" || r.URL.RawQuery != "" {
			t.Errorf("unexpected desktop request %s %s", r.Host, r.RequestURI)
		}
		var ws websocket.Upgrader
		conn, err := ws.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		frame := "screen:" + name
		switch r.URL.Path {
		case "/audio":
			frame = "audio:" + name
		case "/":
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			return
		}
		if err := conn.WriteMessage(websocket.BinaryMessage, []byte(frame)); err != nil {
			return
		}
		_, _, _ = conn.ReadMessage()
	}))
	t.Cleanup(srv.Close)
	return &markerLaunch{binding: name, addr: srv.Listener.Addr().String()}
}

func expectMarker(t *testing.T, conn *websocket.Conn, err error, want string) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	kind, data, err := conn.ReadMessage()
	if err != nil || kind != websocket.BinaryMessage || string(data) != want {
		t.Fatalf("want %q, got %q, %v", want, data, err)
	}
}

func expectReleased(t *testing.T, conn *websocket.Conn) {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, _, err := conn.ReadMessage()
	var timeout net.Error
	if err == nil || (errors.As(err, &timeout) && timeout.Timeout()) {
		t.Fatalf("stream not released: %v", err)
	}
}

func TestDesktopMediaFollowsViewerAndLaunch(t *testing.T) {
	s, m := markerService(t)
	m.launch.Store(desktopMarker(t, "A"))
	viewer := Viewer{SandboxID: 11, Name: "guest", User: "alice"}
	a := open(t, s, "guest")
	if _, err := s.OpenAudio(t.Context(), a.ID, viewer); !errors.Is(err, ErrViewerClosed) {
		t.Fatalf("audio before screen: %v", err)
	}
	screen, err := a.OpenScreen(t.Context(), viewer)
	expectMarker(t, screen, err, "screen:A")
	for _, wrong := range []Viewer{{12, "guest", "alice"}, {11, "other", "alice"}, {11, "guest", "bob"}} {
		if _, err := s.OpenAudio(t.Context(), a.ID, wrong); !errors.Is(err, ErrViewerClosed) {
			t.Fatalf("wrong viewer %+v: %v", wrong, err)
		}
	}
	if m.opens.Load() != 1 {
		t.Fatal("screen-only viewer opened another stream")
	}
	sound, err := s.OpenAudio(t.Context(), a.ID, viewer)
	expectMarker(t, sound, err, "audio:A")
	_ = sound.Close()
	again, err := s.OpenAudio(t.Context(), a.ID, viewer)
	expectMarker(t, again, err, "audio:A")

	m.launch.Store(desktopMarker(t, "B"))
	if _, err := s.OpenAudio(t.Context(), a.ID, viewer); !errors.Is(err, ErrViewerClosed) || m.opens.Load() != 3 {
		t.Fatal("old viewer reached the replacement")
	}
	expectReleased(t, screen)
	expectReleased(t, again)
	b := open(t, s, "guest")
	if b.page == a.page || b.ID == a.ID {
		t.Fatal("replacement reused the old desktop")
	}
	screen, err = b.OpenScreen(t.Context(), viewer)
	expectMarker(t, screen, err, "screen:B")
	if _, err := s.OpenAudio(t.Context(), a.ID, viewer); !errors.Is(err, ErrViewerClosed) {
		t.Fatal("replayed audio joined the new viewer")
	}
	sound, err = s.OpenAudio(t.Context(), b.ID, viewer)
	expectMarker(t, sound, err, "audio:B")
	c := open(t, s, "guest")
	expectReleased(t, screen)
	expectReleased(t, sound)
	if _, err := s.OpenAudio(t.Context(), b.ID, viewer); !errors.Is(err, ErrViewerClosed) {
		t.Fatal("superseded audio on same launch")
	}
	c.Close()
	if m.opens.Load() != 5 || len(m.execs) != 0 {
		t.Fatalf("opens=%d starts=%v", m.opens.Load(), m.execs)
	}
}

func TestViewerCancellationInterruptsAudioHandshake(t *testing.T) {
	s, m := markerService(t)
	m.launch.Store(desktopMarker(t, "A"))
	viewer := Viewer{SandboxID: 11, Name: "guest", User: "alice"}
	se := open(t, s, "guest")
	screen, err := se.OpenScreen(t.Context(), viewer)
	expectMarker(t, screen, err, "screen:A")
	entered, left := make(chan struct{}), make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(entered)
		<-r.Context().Done()
		close(left)
	}))
	defer slow.Close()
	m.launch.Store(&markerLaunch{binding: "A", addr: slow.Listener.Addr().String()})
	result := make(chan error, 1)
	go func() { _, err := s.OpenAudio(t.Context(), se.ID, viewer); result <- err }()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("audio did not reach handshake")
	}
	se.Close()
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("audio opened after close")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("audio dial not cancelled")
	}
	select {
	case <-left:
	case <-time.After(2 * time.Second):
		t.Fatal("leaked audio connection")
	}
	expectReleased(t, screen)
}

// The client can close after HTTP 101, before the socket reader starts.
// Keep the first open context alive until the test releases its probe.
func holdViewerProbe(t *testing.T, s *Service) func() (*Session, error) {
	t.Helper()
	entered, release := make(chan struct{}), make(chan struct{})
	var first atomic.Bool
	s.readyProbe = func(ctx context.Context, _ desktopLaunch) bool {
		if !first.CompareAndSwap(false, true) {
			return true
		}
		close(entered)
		select {
		case <-release:
		case <-ctx.Done():
			return false
		case <-time.After(3 * time.Second):
			t.Error("another open blocked behind the first readiness probe")
		}
		return true
	}
	done := make(chan struct{})
	var se *Session
	var err error
	go func() {
		defer close(done)
		se, err = s.OpenInSandbox(t.Context(), testViewer("guest"), allowViewer, "about:blank")
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("first viewer did not reach probe")
	}
	return func() (*Session, error) {
		t.Helper()
		close(release)
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("late open did not finish")
		}
		return se, err
	}
}

func TestLateProbeCannotSupersedeNewViewer(t *testing.T) {
	s, m := markerService(t)
	peers := make(chan *websocket.Conn, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var upgrader websocket.Upgrader
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		t.Cleanup(func() { _ = conn.Close() })
		peers <- conn
	}))
	t.Cleanup(srv.Close)
	m.launch.Store(&markerLaunch{binding: "A", addr: srv.Listener.Addr().String()})

	finish := holdViewerProbe(t, s)
	viewer := Viewer{SandboxID: 11, Name: "guest", User: "alice"}
	live := open(t, s, viewer.Name)
	screen, err := live.OpenScreen(t.Context(), viewer)
	if err != nil {
		t.Fatal(err)
	}
	rfb := <-peers
	sound, err := s.OpenAudio(t.Context(), live.ID, viewer)
	if err != nil {
		t.Fatal(err)
	}
	pcm := <-peers
	send := func(from, to *websocket.Conn, data string) {
		t.Helper()
		if err := from.WriteMessage(websocket.BinaryMessage, []byte(data)); err != nil {
			t.Fatal(err)
		}
		expectMarker(t, to, nil, data)
	}
	send(rfb, screen, "RFB 003.008\n")
	send(pcm, sound, "\x01\x02\x03\x04")
	if old, err := finish(); old != nil || !errors.Is(err, ErrViewerClosed) {
		t.Fatalf("late open returned %v, replacement closed with %q", err, live.Reason())
	}
	send(screen, rfb, "\x04\x01\x00\x00\x00\x00\x00a") // KeyEvent
	send(screen, rfb, "\x05\x01\x00\x10\x00\x20")      // PointerEvent
	send(rfb, screen, "update")
	send(pcm, sound, "\x05\x06\x07\x08")

	next := open(t, s, viewer.Name)
	expectReleased(t, rfb)
	expectReleased(t, pcm)
	if live.Reason() != "superseded" {
		t.Fatalf("normal takeover: %q", live.Reason())
	}
	live.Close()
	if next.Context().Err() != nil {
		t.Fatal("old close retired the replacement")
	}
	next.Close()
	if s.Stats().TabCount != 0 || m.opens.Load() != 2 {
		t.Fatalf("tabs=%d, media opens=%d", s.Stats().TabCount, m.opens.Load())
	}
}

func TestLateProbeAfterNewViewerCloses(t *testing.T) {
	s, _, _ := newFakeService(Config{MaxTabs: 2, MaxTabsPerContainer: 1})
	t.Cleanup(s.Stop)
	finish := holdViewerProbe(t, s)
	open(t, s, "guest").Close()
	if old, err := finish(); old != nil || !errors.Is(err, ErrViewerClosed) || s.Stats().TabCount != 0 {
		t.Fatalf("late open after close: %v, %+v", err, s.Stats())
	}
}

func TestLateProbeAfterOtherDesktopOpens(t *testing.T) {
	s, _, _ := newFakeService(Config{MaxTabs: 2, MaxTabsPerContainer: 1})
	t.Cleanup(s.Stop)
	finish := holdViewerProbe(t, s)
	other := open(t, s, "other")
	first, err := finish()
	if err != nil || other.Context().Err() != nil || s.Stats().TabCount != 2 {
		t.Fatalf("independent viewers: %v, %v, %+v", err, other.Context().Err(), s.Stats())
	}
	first.Close()
	other.Close()
}

func TestDesktopPageRequiresCurrentViewerAndLaunch(t *testing.T) {
	s, m := markerService(t)
	m.launch.Store(desktopMarker(t, "A"))
	viewer := testViewer("guest")
	allowed := true
	authorize := func(_ context.Context, v Viewer) bool { return allowed && v == viewer }
	for _, wrong := range []Viewer{{12, "guest", "alice"}, {11, "other", "alice"}, {11, "guest", "bob"}} {
		if _, err := s.OpenInSandbox(t.Context(), wrong, authorize, "about:blank"); !errors.Is(err, ErrViewerClosed) {
			t.Fatalf("wrong owner or sandbox accepted: %v", err)
		}
	}
	a, err := s.OpenInSandbox(t.Context(), viewer, authorize, "about:blank")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.OpenScreen(t.Context(), Viewer{11, "guest", "bob"}); !errors.Is(err, ErrViewerClosed) {
		t.Fatalf("screen rebound to another user: %v", err)
	}
	handle := a.Page()
	if err := handle.Goto("http://app.test/A"); err != nil {
		t.Fatal(err)
	}
	checkDenied := func(p Page) {
		t.Helper()
		for _, err := range []error{p.Goto("http://app.test/denied"), p.Navigate("reload"), p.OpenTab("http://app.test/denied"),
			p.SetInspect(true), p.SetViewport(2, 2, 1), p.DispatchKey(KeyEvent{}), p.DispatchMouse(MouseEvent{}), p.StartScreencast(nil)} {
			if !errors.Is(err, ErrViewerClosed) {
				t.Fatalf("stale page accepted control: %v", err)
			}
		}
		if _, err := p.URL(t.Context()); !errors.Is(err, ErrViewerClosed) {
			t.Fatal("stale viewer read the page")
		}
	}
	allowed = false
	checkDenied(handle)
	allowed = true
	a.Close()
	checkDenied(handle)
	b := open(t, s, "guest")
	if b.page != a.page {
		t.Fatal("same launch lost its page")
	}
	checkDenied(handle)
	m.launch.Store(desktopMarker(t, "B"))
	checkDenied(b.Page())
	next := open(t, s, "guest")
	if next.page == b.page || b.Reason() != "gateway" {
		t.Fatal("replacement launch retained a previous viewer or page")
	}
	checkDenied(b.Page())
}

func TestDelayedReadinessCannotReuseRetiredLaunch(t *testing.T) {
	s, m := markerService(t)
	m.launch.Store(desktopMarker(t, "A"))
	a := open(t, s, "guest")
	finish := holdViewerProbe(t, s)
	m.launch.Store(desktopMarker(t, "B"))
	if se, err := finish(); se != nil || !errors.Is(err, ErrInternalEndpointMissing) {
		t.Fatalf("retired launch reused after probe: %v %v", se, err)
	}
	if err := a.Page().Goto("http://app.test/old"); !errors.Is(err, ErrViewerClosed) {
		t.Fatal("retired launch still had control")
	}
}
