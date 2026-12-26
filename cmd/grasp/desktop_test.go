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
	cfg, services := openCompiledServices(t)
	core, err := startInstallationServices(t.Context(), cfg, services)
	if err != nil {
		t.Fatal(err)
	}
	defer core.close(context.Background())
	fg := sandboxtest.New(t)
	project, err := startProjectServices(t.Context(), t.Context(), core, fg.Client(), sandboxtest.InstallationID)
	if err != nil {
		t.Fatal(err)
	}
	defer project.close()
	runtime := project.httpRuntime(cfg, lifecycle.NewCoordinator(shutdownHTTPTimeout), services.Identity.Service.SSHKeys, nil)
	router, err := core.Http.Router(runtime)
	if err != nil {
		t.Fatal(err)
	}
	if err := core.features.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer core.features.Stop(context.Background())
	server := httptest.NewServer(router)
	defer server.Close()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var upgrade websocket.Upgrader
		conn, err := upgrade.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		frame := "RFB 003.008\n"
		if r.URL.Path == "/audio" {
			frame = "\x01\x02"
		}
		_ = conn.WriteMessage(websocket.BinaryMessage, []byte(frame))
		_, _, _ = conn.ReadMessage()
	}))
	defer upstream.Close()
	sb := sandboxschema.Sandbox{Name: sandboxtest.LocalID("desktop"), ProjectID: "project", ProjectOwner: "alice", Status: sandboxstate.SandboxStatusRunning}
	db := core.Storage.DB
	if err := db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	fg.Seed(sb.Name)
	endpoints := map[string]string{"session": "127.0.0.1:34567", "novnc": upstream.Listener.Addr().String(), "cdp": "127.0.0.1:9222"}
	fg.SetEndpoints(sb.Name, endpoints)
	login := func(user string) string {
		t.Helper()
		authtest.SeedAccount(t, db, user, "fixture-password", false)
		resp, err := server.Client().Post(server.URL+"/api/auth/login", "application/json", strings.NewReader(fmt.Sprintf(`{"username":%q,"password":"fixture-password"}`, user)))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		for _, cookie := range resp.Cookies() {
			if cookie.Name == auth.CookieName {
				return cookie.Name + "=" + cookie.Value
			}
		}
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("login failed: %d %s", resp.StatusCode, body)
		return ""
	}
	alice, bob := login("alice"), login("bob")
	dial := func(stream, cookie string, want int) *websocket.Conn {
		t.Helper()
		u := fmt.Sprintf("ws%s/sandbox-%s/%d/ws", strings.TrimPrefix(server.URL, "http"), stream, sb.ID)
		h := http.Header{"Origin": {server.URL}, "Cookie": {cookie}}
		conn, resp, err := websocket.DefaultDialer.DialContext(t.Context(), u, h)
		if resp == nil || resp.StatusCode != want || (err == nil) != (want == http.StatusSwitchingProtocols) {
			t.Fatalf("upgrade %s: want %d, got %v %v", stream, want, resp, err)
		}
		return conn
	}
	for _, stream := range []string{"vnc", "audio"} {
		dial(stream, "", http.StatusUnauthorized)
		dial(stream, bob, http.StatusNotFound)
	}
	read := func(c *websocket.Conn, typ int, expected string) {
		t.Helper()
		_ = c.SetReadDeadline(time.Now().Add(15 * time.Second))
		kind, msg, err := c.ReadMessage()
		if err != nil || kind != typ || !strings.Contains(string(msg), expected) {
			t.Fatalf("expected %q, got %d %q %v", expected, kind, msg, err)
		}
	}
	audio := dial("audio", alice, http.StatusSwitchingProtocols)
	defer audio.Close()
	read(audio, websocket.BinaryMessage, "\x01\x02")
	cdp := os.Getenv("PREVIEW_DESKTOP_CDP")
	// Without a CDP endpoint, the upgrade still checks project ownership
	// before reporting that the sandbox has no display.
	endpoints["cdp"] = cdp
	fg.SetEndpoints(sb.Name, endpoints)
	vnc := dial("vnc", alice, http.StatusSwitchingProtocols)
	defer vnc.Close()
	if cdp != "" {
		read(vnc, websocket.TextMessage, `"type":"ready"`)
		read(vnc, websocket.BinaryMessage, "RFB 003.008")
	} else {
		read(vnc, websocket.TextMessage, `"type":"error"`)
	}
	if err := core.features.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if cdp != "" {
		read(vnc, websocket.TextMessage, `"reason":"shutdown"`)
	}
	_ = audio.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, _, err := audio.ReadMessage(); err == nil {
		t.Fatal("audio still active")
	} else if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatal("audio not closed on stop")
	}
	for _, stream := range []string{"vnc", "audio"} {
		dial(stream, alice, http.StatusServiceUnavailable)
	}
}
