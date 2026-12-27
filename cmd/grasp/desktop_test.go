package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/plugins/identity/accounts/authtest"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

// Exercise the generated mounts with real login cookies and loopback streams.
// PREVIEW_DESKTOP_CDP optionally points at an isolated local Chromium host:port
// for the full ready/RFB exchange. The default run needs no browser.
func TestDesktopConnectionAndStop(t *testing.T) {
	plugintest.Requires(t, "desktop-browser")
	fg := sandboxtest.New(t)
	server := startDesktopTestServer(t, fg)
	endpoints := map[string]string{"session": "127.0.0.1:34567", "cdp": "127.0.0.1:9222"}
	fg.SetEndpoints(server.sandbox.Name, endpoints)

	alice, bob := server.login(t, "alice"), server.login(t, "bob")
	server.dial(t, "vnc", "", http.StatusUnauthorized)
	server.dial(t, "vnc", bob, http.StatusNotFound)
	for _, cookie := range []string{"", bob, alice} {
		server.dial(t, "audio", cookie, http.StatusNotFound)
	}

	// Without a CDP endpoint, the upgrade still checks project ownership
	// before reporting that the sandbox has no display.
	cdp := os.Getenv("PREVIEW_DESKTOP_CDP")
	endpoints["cdp"] = cdp
	fg.SetEndpoints(server.sandbox.Name, endpoints)
	vnc := server.dial(t, "vnc", alice, http.StatusSwitchingProtocols)
	if cdp != "" {
		viewer := desktopReady(t, vnc)
		checkDesktopAudio(t, vnc, "unknown", 1, true, false)
		checkDesktopAudio(t, vnc, viewer, 2, true, true)
	} else {
		expectDesktopFrame(t, vnc, websocket.TextMessage, `"type":"error"`)
	}

	if err := server.core.features.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if cdp != "" {
		expectDesktopFrame(t, vnc, websocket.TextMessage, `"reason":"shutdown"`)
		expectDesktopClosed(t, vnc)
	}
	server.dial(t, "vnc", alice, http.StatusServiceUnavailable)
}

// Two independent routers and browser services share one installation. No
// second HTTP request has to find the process that owns the picture.
func TestDesktopAcrossServers(t *testing.T) {
	plugintest.Requires(t, "desktop-browser")
	cdp := os.Getenv("PREVIEW_DESKTOP_CDP")
	if cdp == "" {
		t.Skip("requires an isolated Chromium")
	}
	cfg := compiledServiceConfig(t)
	cfg.Database = config.DatabaseConfig{Driver: config.DatabaseDriverPostgres, DSN: databasetest.PostgresDSN(t)}
	fg := sandboxtest.New(t)
	upstream := httptest.NewServer(http.HandlerFunc(serveTestDesktopStream))
	t.Cleanup(upstream.Close)
	a := desktopReplica(t, fg, cfg, upstream.Listener.Addr().String())
	b := desktopReplica(t, fg, cfg, upstream.Listener.Addr().String())
	if a.core == b.core || a.sandbox.ID != b.sandbox.ID {
		t.Fatal("expected independent installations sharing one sandbox")
	}
	fg.SetEndpoints(a.sandbox.Name, map[string]string{"session": "127.0.0.1:34567", "cdp": cdp})
	cookie := a.login(t, "alice")
	old := "expired"
	for i, server := range []*sandboxTestServer{a, b, a} {
		t.Run([]string{"A", "B", "A-again"}[i], func(t *testing.T) {
			vnc := server.dial(t, "vnc", cookie, http.StatusSwitchingProtocols)
			viewer := desktopReady(t, vnc)
			checkDesktopAudio(t, vnc, old, 1, true, false)
			checkDesktopAudio(t, vnc, viewer, 2, true, true)
			checkDesktopAudio(t, vnc, old, 2, false, false)
			checkDesktopAudio(t, vnc, viewer, 2, false, false)
			if err := vnc.WriteMessage(websocket.BinaryMessage, []byte("still watching")); err != nil {
				t.Fatal(err)
			}
			expectDesktopFrame(t, vnc, websocket.BinaryMessage, "\x01still watching")
			checkDesktopAudio(t, vnc, viewer, 3, true, true)
			old = viewer
		})
	}
}

// Keep the Gateway running to model a delayed stop. A stale browser must
// respect the persisted decision before it calls the Gateway.
func TestDesktopReconnectAfterManualStop(t *testing.T) {
	plugintest.Requires(t, "desktop-browser")
	fg := sandboxtest.New(t)
	var starts atomic.Int32
	fg.OnStart = func(gateway.GWStartOptions) { starts.Add(1) }
	server := startDesktopTestServer(t, fg)
	alice := server.login(t, "alice")
	var screen *websocket.Conn
	var viewer string
	if cdp := os.Getenv("PREVIEW_DESKTOP_CDP"); cdp != "" {
		fg.SetEndpoints(server.sandbox.Name, map[string]string{"session": "127.0.0.1:34567", "cdp": cdp})
		screen = server.dial(t, "vnc", alice, http.StatusSwitchingProtocols)
		viewer = desktopReady(t, screen)
	}
	if err := server.core.Storage.DB.Model(&server.sandbox).Update("status", sandboxstate.SandboxStatusStopped).Error; err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		server.dial(t, "vnc", alice, http.StatusGone)
		server.dial(t, "audio", alice, http.StatusNotFound)
		if screen != nil {
			checkDesktopAudio(t, screen, viewer, i+1, true, false)
		}
	}
	if starts.Load() != 0 {
		t.Fatalf("stopped guest resumed %d times", starts.Load())
	}
	var saved sandboxschema.Sandbox
	if err := server.core.Storage.DB.First(&saved, server.sandbox.ID).Error; err != nil || saved.Status != sandboxstate.SandboxStatusStopped {
		t.Fatalf("manual stop changed: %v %v", saved.Status, err)
	}
}

type sandboxTestServer struct {
	core    *installationServices
	server  *httptest.Server
	sandbox sandboxschema.Sandbox
}

func startDesktopTestServer(t *testing.T, fg *sandboxtest.FakeGateway) *sandboxTestServer {
	t.Helper()
	cfg := compiledServiceConfig(t)
	if os.Getenv("TEST_POSTGRES_DSN") != "" {
		cfg.Database = config.DatabaseConfig{Driver: config.DatabaseDriverPostgres, DSN: databasetest.PostgresDSN(t)}
	}
	upstream := httptest.NewServer(http.HandlerFunc(serveTestDesktopStream))
	t.Cleanup(upstream.Close)
	return desktopReplica(t, fg, cfg, upstream.Listener.Addr().String())
}

func desktopReplica(t *testing.T, fg *sandboxtest.FakeGateway, cfg *config.Config, addr string) *sandboxTestServer {
	t.Helper()
	core := openPreviewInstallation(t, cfg)
	name := sandboxtest.LocalID("desktop")
	client := fg.DesktopClient(name, addr)
	project, err := startProjectServices(t.Context(), t.Context(), core, client, sandboxtest.InstallationID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(project.close)
	runtime := project.httpRuntime(cfg, lifecycle.NewCoordinator(shutdownHTTPTimeout), core.Identity.Service.SSHKeys)
	router, err := core.Http.Router(runtime)
	if err != nil {
		t.Fatal(err)
	}
	if err := core.features.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := core.features.Stop(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	sb := sandboxschema.Sandbox{Name: name, ProjectID: "project", ProjectOwner: "alice", Status: sandboxstate.SandboxStatusRunning}
	if err := core.Storage.DB.Where("name = ?", name).FirstOrCreate(&sb).Error; err != nil {
		t.Fatal(err)
	}
	fg.Seed(sb.Name)
	return &sandboxTestServer{core: core, server: server, sandbox: sb}
}

func serveTestDesktopStream(w http.ResponseWriter, r *http.Request) {
	var upgrade websocket.Upgrader
	conn, err := upgrade.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	frame := "RFB 003.008\n"
	if r.URL.Path == "/audio" {
		frame = "\x01\x02"
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, []byte(frame)); err != nil {
		return
	}
	for {
		kind, data, err := conn.ReadMessage()
		if err != nil || conn.WriteMessage(kind, data) != nil {
			return
		}
	}
}

func (s *sandboxTestServer) login(t *testing.T, user string) string {
	t.Helper()
	authtest.SeedAccount(t, s.core.Storage.DB, user, "fixture-password", false)
	body := fmt.Sprintf(`{"username":%q,"password":"fixture-password"}`, user)
	resp, err := s.server.Client().Post(s.server.URL+"/api/auth/login", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer closePreviewTestResource(t, resp.Body)
	for _, cookie := range resp.Cookies() {
		if resp.StatusCode == http.StatusOK && cookie.Name == auth.CookieName {
			return cookie.Name + "=" + cookie.Value
		}
	}
	message, _ := io.ReadAll(resp.Body)
	t.Fatalf("login failed: %d %s", resp.StatusCode, message)
	return ""
}

func (s *sandboxTestServer) dial(t *testing.T, stream, cookie string, want int) *websocket.Conn {
	t.Helper()
	u := fmt.Sprintf("ws%s/sandbox-%s/%d/ws", strings.TrimPrefix(s.server.URL, "http"), stream, s.sandbox.ID)
	h := http.Header{"Origin": {s.server.URL}, "Cookie": {cookie}}
	conn, resp, err := websocket.DefaultDialer.DialContext(t.Context(), u, h)
	if resp != nil {
		defer closePreviewTestResource(t, resp.Body)
	}
	if conn != nil {
		t.Cleanup(func() { closePreviewTestResource(t, conn) })
	}
	if resp == nil || resp.StatusCode != want || (err == nil) != (want == http.StatusSwitchingProtocols) {
		t.Fatalf("upgrade %s: want %d, got %v %v", stream, want, resp, err)
	}
	return conn
}

func desktopReady(t *testing.T, conn *websocket.Conn) string {
	t.Helper()
	msg := expectDesktopFrame(t, conn, websocket.TextMessage, `"type":"ready"`)
	var ready struct{ Viewer string }
	if err := json.Unmarshal(msg, &ready); err != nil || ready.Viewer == "" {
		t.Fatalf("missing viewer in %s: %v", msg, err)
	}
	expectDesktopFrame(t, conn, websocket.BinaryMessage, "\x01RFB 003.008")
	return ready.Viewer
}

func checkDesktopAudio(t *testing.T, conn *websocket.Conn, viewer string, id int, on, want bool) {
	t.Helper()
	if err := conn.WriteJSON(map[string]any{"type": "audio", "id": id, "on": on, "viewer": viewer}); err != nil {
		t.Fatal(err)
	}
	msg := expectDesktopFrame(t, conn, websocket.TextMessage, `"type":"audio"`)
	var reply struct {
		Viewer string
		ID     int
		On     *bool
	}
	if err := json.Unmarshal(msg, &reply); err != nil || reply.Viewer != viewer || reply.ID != id || reply.On == nil || *reply.On != want {
		t.Fatalf("want audio for %q %d=%t, got %s", viewer, id, want, msg)
	}
	if want {
		expectDesktopFrame(t, conn, websocket.BinaryMessage, "\x02\x01\x02")
	}
}

func expectDesktopFrame(t *testing.T, conn *websocket.Conn, typ int, expected string) []byte {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(15 * time.Second)); err != nil {
		t.Fatal(err)
	}
	kind, msg, err := conn.ReadMessage()
	if err != nil || kind != typ || !strings.Contains(string(msg), expected) {
		t.Fatalf("expected %q, got %d %q %v", expected, kind, msg, err)
	}
	return msg
}

func expectDesktopClosed(t *testing.T, screen *websocket.Conn) {
	t.Helper()
	if err := screen.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := screen.ReadMessage(); err == nil {
		t.Fatal("media still active")
	} else if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatal("media not closed on stop")
	}
}
