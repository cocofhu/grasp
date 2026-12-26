package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/plugins/identity/accounts/authtest"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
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
	upstream := httptest.NewServer(http.HandlerFunc(serveTestDesktopStream))
	t.Cleanup(upstream.Close)
	endpoints := map[string]string{"session": "127.0.0.1:34567", "novnc": upstream.Listener.Addr().String(), "cdp": "127.0.0.1:9222"}
	fg.SetEndpoints(server.sandbox.Name, endpoints)

	alice, bob := server.login(t, "alice"), server.login(t, "bob")
	for _, stream := range []string{"vnc", "audio"} {
		server.dial(t, stream, "", http.StatusUnauthorized)
		server.dial(t, stream, bob, http.StatusNotFound)
	}
	audio := server.dial(t, "audio", alice, http.StatusSwitchingProtocols)
	expectDesktopFrame(t, audio, websocket.BinaryMessage, "\x01\x02")

	// Without a CDP endpoint, the upgrade still checks project ownership
	// before reporting that the sandbox has no display.
	cdp := os.Getenv("PREVIEW_DESKTOP_CDP")
	endpoints["cdp"] = cdp
	fg.SetEndpoints(server.sandbox.Name, endpoints)
	vnc := server.dial(t, "vnc", alice, http.StatusSwitchingProtocols)
	if cdp != "" {
		expectDesktopFrame(t, vnc, websocket.TextMessage, `"type":"ready"`)
		expectDesktopFrame(t, vnc, websocket.BinaryMessage, "RFB 003.008")
	} else {
		expectDesktopFrame(t, vnc, websocket.TextMessage, `"type":"error"`)
	}

	if err := server.core.features.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if cdp != "" {
		expectDesktopFrame(t, vnc, websocket.TextMessage, `"reason":"shutdown"`)
	}
	expectDesktopAudioClosed(t, audio)
	for _, stream := range []string{"vnc", "audio"} {
		server.dial(t, stream, alice, http.StatusServiceUnavailable)
	}
}

type sandboxTestServer struct {
	core    *installationServices
	server  *httptest.Server
	sandbox sandboxschema.Sandbox
}

func startDesktopTestServer(t *testing.T, fg *sandboxtest.FakeGateway) *sandboxTestServer {
	t.Helper()
	core, cfg := previewInstallation(t)
	project, err := startProjectServices(t.Context(), t.Context(), core, fg.Client(), sandboxtest.InstallationID)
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
	sb := sandboxschema.Sandbox{Name: sandboxtest.LocalID("desktop"), ProjectID: "project", ProjectOwner: "alice", Status: sandboxstate.SandboxStatusRunning}
	if err := core.Storage.DB.Create(&sb).Error; err != nil {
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
	_, _, _ = conn.ReadMessage()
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

func expectDesktopFrame(t *testing.T, conn *websocket.Conn, typ int, expected string) {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(15 * time.Second)); err != nil {
		t.Fatal(err)
	}
	kind, msg, err := conn.ReadMessage()
	if err != nil || kind != typ || !strings.Contains(string(msg), expected) {
		t.Fatalf("expected %q, got %d %q %v", expected, kind, msg, err)
	}
}

func expectDesktopAudioClosed(t *testing.T, audio *websocket.Conn) {
	t.Helper()
	if err := audio.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := audio.ReadMessage(); err == nil {
		t.Fatal("audio still active")
	} else if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatal("audio not closed on stop")
	}
}
