package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

// Keep the real login, resident lookup, configured pool, Browser streams,
// discovery and Rod. Only Chromium and the guest display speak fixture data.
func TestDesktopBrowserControl(t *testing.T) {
	plugintest.Requires(t, "desktop-browser")
	cdp := &desktopCDP{t: t}
	cdp.location.Store("http://app.test/marker")
	browser := httptest.NewServer(cdp)
	t.Cleanup(browser.Close)
	fg := sandboxtest.New(t)
	server := desktopWithBrowser(t, fg, browser.Listener.Addr().String())
	// Neither a published endpoint nor the discovery authority can select a peer.
	fg.SetEndpoints(server.sandbox.Name, map[string]string{"cdp": "127.0.0.1:1"})
	server.dial(t, "vnc", server.login(t, "bob"), http.StatusNotFound)
	if cdp.discoveries.Load() != 0 {
		t.Fatal("unauthorized viewer reached discovery")
	}
	alice := server.login(t, "alice")
	open := func(want string) *websocket.Conn {
		t.Helper()
		vnc := server.dial(t, "vnc", alice, http.StatusSwitchingProtocols)
		msg := expectDesktopFrame(t, vnc, websocket.TextMessage, `"type":"ready"`)
		var ready struct{ URL, Viewer string }
		if err := json.Unmarshal(msg, &ready); err != nil || ready.URL != want || ready.Viewer == "" {
			t.Fatalf("wrong target: %s", msg)
		}
		expectDesktopFrame(t, vnc, websocket.BinaryMessage, "\x01RFB 003.008")
		return vnc
	}
	first := open("http://app.test/marker")
	if cdp.discoveries.Load() != 2 || cdp.engine.Load() == nil {
		t.Fatal("expected distinct probe and Rod attachments")
	}
	navigateDesktop(t, first, "http://app.test/second")
	if cdp.location.Load() != "http://app.test/second" {
		t.Fatal("control missed the visible target")
	}
	old := cdp.engine.Load()
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	second := open("http://app.test/second")
	if cdp.engine.Load() == old || cdp.discoveries.Load() != 4 {
		t.Fatal("stale browser stream reused after disconnect")
	}
	expectDesktopFrame(t, first, websocket.TextMessage, `"reason":"superseded"`)
	expectDesktopClosed(t, first)
	navigateDesktop(t, second, "http://app.test/third")
	if err := server.core.Storage.DB.Model(&server.sandbox).Update("status", sandboxstate.SandboxStatusStopped).Error; err != nil {
		t.Fatal(err)
	}
	navigateDesktop(t, second, "http://app.test/denied")
	if cdp.location.Load() != "http://app.test/third" {
		t.Fatal("a stopped viewer retained control")
	}
	if err := server.core.features.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	sandboxtest.WaitFor(t, "Browser stream close", func() bool { return cdp.active.Load() == 0 })
}

// An echoed RFB message follows navigation on the same input loop.
func navigateDesktop(t *testing.T, vnc *websocket.Conn, url string) {
	t.Helper()
	if err := vnc.WriteJSON(map[string]string{"type": "navigate", "action": "goto", "url": url}); err != nil {
		t.Fatal(err)
	}
	if err := vnc.WriteMessage(websocket.BinaryMessage, []byte("sync")); err != nil {
		t.Fatal(err)
	}
	expectDesktopFrame(t, vnc, websocket.BinaryMessage, "\x01sync")
}

type desktopCDP struct {
	t                   *testing.T
	discoveries, active atomic.Int32
	engine              atomic.Pointer[websocket.Conn]
	location            atomic.Value
}

func (d *desktopCDP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Host != "127.0.0.1:9222" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
		d.t.Error("unexpected browser host or forwarded credentials")
	}
	switch r.RequestURI {
	case "/json/version":
		d.discoveries.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]string{"webSocketDebuggerUrl": "ws://other.invalid:9222/devtools/browser/current"})
		return
	case "/devtools/browser/current":
	default:
		d.t.Errorf("unexpected browser path %s", r.RequestURI)
		http.NotFound(w, r)
		return
	}
	ws, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
	if err != nil {
		d.t.Error(err)
		return
	}
	d.active.Add(1)
	defer d.active.Add(-1)
	defer func() { _ = ws.Close() }()
	for {
		var cmd struct {
			ID                int
			Method, SessionID string
			Params            struct {
				TargetID, URL string
				Hidden        bool
			}
		}
		if ws.ReadJSON(&cmd) != nil {
			return
		}
		info := func(id string) map[string]any {
			url := d.location.Load()
			if id == "extension" {
				url = "chrome-extension://internal"
			}
			return map[string]any{"targetId": id, "type": "page", "url": url}
		}
		result := map[string]any{}
		switch cmd.Method {
		case "Target.createTarget":
			if !cmd.Params.Hidden {
				d.t.Error("created another visible tab")
			}
			result["targetId"] = "probe"
		case "Target.setDiscoverTargets":
			d.engine.Store(ws)
		case "Target.getTargets":
			result["targetInfos"] = []any{info("extension"), info("visible")}
		case "Target.attachToTarget":
			result["sessionId"] = "session-" + cmd.Params.TargetID
		case "Target.getTargetInfo":
			result["targetInfo"] = info(cmd.Params.TargetID)
		case "Page.navigate":
			if cmd.SessionID != "session-visible" {
				d.t.Error("navigation reached another target")
			}
			d.location.Store(cmd.Params.URL)
		case "Browser.close", "Target.closeTarget":
			d.t.Error("closed the guest browser or its page")
		}
		if ws.WriteJSON(map[string]any{"id": cmd.ID, "result": result}) != nil {
			return
		}
	}
}
