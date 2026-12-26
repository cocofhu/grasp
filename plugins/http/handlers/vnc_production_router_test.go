package handlers_test

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/internal/plugintest"
	sessionapp "github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session/sessiontest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/http/router"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

// g4.1: production paths registered by RouteInputs.Router. /sandbox-vnc/:id/ws is
// the only signed-in VNC address; per-port preview-vnc addresses are gone.

func wsUpgradeRequest(path string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	return req
}

func assertNoWSUpgrade(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	if strings.EqualFold(w.Header().Get("Upgrade"), "websocket") {
		t.Fatalf("must not upgrade websocket, status=%d body=%s", w.Code, w.Body.String())
	}
	if w.Code == http.StatusSwitchingProtocols {
		t.Fatalf("must not switch protocols: %d %s", w.Code, w.Body.String())
	}
}

func assertDesktopRouteAbsent(t *testing.T, w *httptest.ResponseRecorder, path string) {
	t.Helper()
	// Distinguish the router's 404 from a mounted handler hiding a sandbox.
	if w.Code != http.StatusNotFound || w.Body.String() != "not found: "+path {
		t.Fatalf("expected unmounted %s, got %d %q", path, w.Code, w.Body.String())
	}
	assertNoWSUpgrade(t, w)
}

func desktopRouteStatus(selectedStatus int) int {
	if !plugintest.Selected("desktop-browser") {
		return http.StatusNotFound
	}
	return selectedStatus
}

func TestProductionSandboxVNCRequiresSessionNoCookie(t *testing.T) {
	hn := newHarness(t)
	w := httptest.NewRecorder()
	hn.r.ServeHTTP(w, wsUpgradeRequest("/sandbox-vnc/1/ws"))
	if want := desktopRouteStatus(http.StatusUnauthorized); w.Code != want {
		t.Fatalf("want %d got %d %s", want, w.Code, w.Body.String())
	}
	assertNoWSUpgrade(t, w)
}

func TestProductionSandboxAudioRequiresSession(t *testing.T) {
	hn := newHarness(t)
	w := httptest.NewRecorder()
	hn.r.ServeHTTP(w, wsUpgradeRequest("/sandbox-audio/1/ws"))
	if want := desktopRouteStatus(http.StatusUnauthorized); w.Code != want {
		t.Fatalf("want %d got %d %s", want, w.Code, w.Body.String())
	}
	assertNoWSUpgrade(t, w)

	w = httptest.NewRecorder()
	req := wsUpgradeRequest("/sandbox-audio/1/ws")
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
	hn.r.ServeHTTP(w, req)
	assertDesktopSocketWithoutSandbox(t, w, req.URL.Path)
}

func TestProductionSandboxVNCValidSessionEntersHandler(t *testing.T) {
	hn := newHarness(t)
	w := httptest.NewRecorder()
	req := wsUpgradeRequest("/sandbox-vnc/1/ws")
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
	hn.r.ServeHTTP(w, req)
	assertDesktopSocketWithoutSandbox(t, w, req.URL.Path)
}

func assertDesktopSocketWithoutSandbox(t *testing.T, w *httptest.ResponseRecorder, path string) {
	t.Helper()
	if !plugintest.Selected("desktop-browser") {
		assertDesktopRouteAbsent(t, w, path)
		return
	}
	// A valid session reaches the missing sandbox (404) or unavailable desktop service (503).
	if (w.Code != http.StatusNotFound && w.Code != http.StatusServiceUnavailable) || w.Body.String() == "not found: "+path {
		t.Fatalf("want 404/503 business response, got %d %s", w.Code, w.Body.String())
	}
	assertNoWSUpgrade(t, w)
}

func TestProductionSandboxClipboardRequiresProjectOwner(t *testing.T) {
	hn := newHarness(t)
	hn.h.Conversation = sessionapp.Open(sessiontest.Stores(hn.db, nil), nil, hn.agents, nil)
	platform := httptest.NewServer(hn.r)
	defer platform.Close()
	var calls atomic.Int32
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/login" {
			http.SetCookie(w, &http.Cookie{Name: "agentchat_session", Value: "desktop", Path: "/"})
			return
		}
		if cookie, err := r.Cookie("agentchat_session"); err != nil || cookie.Value != "desktop" {
			http.Error(w, "session", http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/api/desktop/clipboard" {
			http.NotFound(w, r)
			return
		}
		calls.Add(1)
		_, _ = io.WriteString(w, `{"generation":"x11","revision":1,"owned":true}`)
	}))
	defer bridge.Close()
	host, portStr, err := net.SplitHostPort(strings.TrimPrefix(bridge.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatal(err)
	}
	for _, owner := range []string{"other-user", "admin"} {
		session := conversationschema.Conversation{ID: "conversation-clipboard-" + owner, UserID: owner, AgentName: "a", Status: sessionstate.Running}
		if err := hn.db.Create(&session).Error; err != nil {
			t.Fatal(err)
		}
		row := sandboxschema.Sandbox{Name: sandboxtest.LocalID(session.ID), Token: "desktop", SupportsACP: true, Status: "running", ProjectID: session.ID, ProjectOwner: owner}
		hn.fg.SeedSession(row.Name, net.JoinHostPort(host, strconv.Itoa(port)))
		if err := hn.db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		endpoint := platform.URL + "/api/sandboxes/" + uintToStr(row.ID) + "/desktop/clipboard"
		for _, tc := range []struct {
			method string
			body   io.Reader
			status int
		}{
			{http.MethodGet, nil, http.StatusOK},
			{http.MethodPut, strings.NewReader(`{"text":"clipboard test"}`), http.StatusOK},
		} {
			wantStatus, wantCalls := http.StatusNotFound, calls.Load()
			if owner == "admin" && plugintest.Selected("desktop-browser") {
				wantStatus = tc.status
				wantCalls++
			}
			req, err := http.NewRequestWithContext(t.Context(), tc.method, endpoint, tc.body)
			if err != nil {
				t.Fatal(err)
			}
			req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
			req.Header.Set("Content-Type", "application/json")
			resp, err := platform.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != wantStatus || calls.Load() != wantCalls {
				t.Fatalf("%s sandbox owned by %s: status %d, calls %d: %s", tc.method, owner, resp.StatusCode, calls.Load(), body)
			}
		}
	}
}

func TestProductionPreviewOriginCannotUseWorkspaceCookie(t *testing.T) {
	hn := newHarness(t)
	for _, tc := range []struct {
		method string
		path   string
		want   int
	}{
		{http.MethodGet, "/api/auth/me", http.StatusForbidden},
		{http.MethodGet, "/api/conversations/other-session/chat", http.StatusForbidden},
		{http.MethodGet, "/api/sandboxes/1/terminal", http.StatusForbidden},
		{http.MethodGet, "/sandbox-vnc/1/ws", desktopRouteStatus(http.StatusForbidden)},
		{http.MethodGet, "/sandbox-audio/1/ws", desktopRouteStatus(http.StatusForbidden)},
		{http.MethodPost, "/api/auth/logout", http.StatusForbidden},
	} {
		t.Run(tc.path, func(t *testing.T) {
			req := wsUpgradeRequest(tc.path)
			req.Method = tc.method
			req.Host = "127.0.0.1:5173"
			req.Header.Set("Origin", "http://127.0.0.1:19000")
			req.Header.Set("Sec-Fetch-Site", "same-site")
			req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
			w := httptest.NewRecorder()
			hn.r.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("cross-origin session request got %d, want %d", w.Code, tc.want)
			}
			assertNoWSUpgrade(t, w)
		})
	}
}

func TestProductionWorkspaceSocketRejectsPreviewOrigin(t *testing.T) {
	hn := newHarness(t)
	srv := httptest.NewServer(hn.r)
	defer srv.Close()
	address := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/conversations/other-session/chat"
	headers := http.Header{
		"Origin": {"http://127.0.0.1:19000"},
		"Cookie": {(&http.Cookie{Name: auth.CookieName, Value: hn.cookie}).String()},
	}
	conn, resp, err := websocket.DefaultDialer.Dial(address, headers)
	if conn != nil {
		_ = conn.Close()
		t.Fatal("a preview origin upgraded an authenticated workspace socket")
	}
	if resp != nil {
		_ = resp.Body.Close()
	}
	if err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected cross-origin upgrade to return 403, got %v", err)
	}
}

func TestProductionPerPortPreviewVNCRouteRemoved(t *testing.T) {
	hn := newHarness(t)
	w := httptest.NewRecorder()
	req := wsUpgradeRequest("/preview-vnc/r/n/5173/ws")
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
	hn.r.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("want 404 for removed per-port VNC route, got %d %s", w.Code, w.Body.String())
	}
	assertNoWSUpgrade(t, w)
}

func TestProductionVNCAuthNilDoesNotRequireSession(t *testing.T) {
	hn := newHarness(t)
	hn.h.Auth = nil
	r := router.RouteInputs{}.Router(hn.h, nil)
	for _, path := range []string{"/sandbox-vnc/1/ws"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, wsUpgradeRequest(path))
		if !plugintest.Selected("desktop-browser") {
			assertDesktopRouteAbsent(t, w, path)
			continue
		}
		if w.Code == http.StatusUnauthorized {
			t.Fatalf("%s Auth==nil must not 401: %s", path, w.Body.String())
		}
		assertNoWSUpgrade(t, w)
	}
}

// g4.2: Preview HTTP reverse-proxy stays outside Session (iframe cannot send cf_session).
func TestPreviewHTTPProxyDoesNotRequireSession(t *testing.T) {
	hn := newHarness(t)
	w := httptest.NewRecorder()
	hn.r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/preview/r/5173/", nil))
	if w.Code == http.StatusUnauthorized {
		t.Fatalf("Preview HTTP must not require session, got 401 %s", w.Body.String())
	}
}
