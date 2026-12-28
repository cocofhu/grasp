package handlers_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/http/mount"
	"github.com/cocofhu/grasp/plugins/http/router"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	preview "github.com/cocofhu/grasp/plugins/preview"
	previewtest "github.com/cocofhu/grasp/plugins/preview/previewtest"
	previewsettings "github.com/cocofhu/grasp/plugins/preview/settings"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	sandboxsettings "github.com/cocofhu/grasp/plugins/sandbox/settings"
)

func seedExposedSubdomainHarness(t *testing.T, baseA, baseB string, upstreamURL string) (*harness, string, *sandboxschema.Sandbox) {
	t.Helper()
	hn := newHarness(t)
	// These fixtures install their own picker independently of the product.
	hn.h.PageHarness = nil
	conns := []sandboxsettings.PreviewConnection{
		{ConnID: "local", BaseURL: baseA},
	}
	if baseB != "" {
		conns = append(conns, sandboxsettings.PreviewConnection{ConnID: "other", BaseURL: baseB})
	}
	pol, _, err := preview.NewPolicy(previewsettings.PolicyOptions{
		PublicAdvertise: "https://grasp.example.com",
		Production:      true,
		Connections:     conns,
	})
	if err != nil {
		t.Fatalf("NewPolicy: %v", err)
	}
	preview := previewtest.New(hn.db, hn.h.Sbx.Manager(), preview.Options{Policy: pol})
	hn.h.Preview = preview
	hn.r = router.RouteInputs{}.Router(hn.h, nil)

	project := "project"
	row := sandboxschema.Sandbox{Name: sandboxtest.LocalID("e2b-sb-1"), ProjectID: project, ProjectOwner: "admin", Status: "running"}
	if err := hn.db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	if err := hn.db.Create(&conversationschema.Conversation{ID: "chat-sub", UserID: "admin", ProjectID: project, SandboxID: row.ID, Status: sessionstate.Running}).Error; err != nil {
		t.Fatal(err)
	}
	hn.fg.RuntimeBinding = "launch-preview"
	hn.fg.Seed(row.Name)
	hn.fg.SetEndpoints(row.Name, map[string]string{
		"5173": strings.TrimPrefix(upstreamURL, "http://"),
	})

	key := strings.Repeat("a", 32)
	if err := preview.ReplacePreview(t.Context(), previewtypes.PreviewPort{
		SessionID: "chat-sub", Kind: previewtypes.PreviewPortKindPort, Port: 5173,
		ProxyURL:       "/preview/chat-sub/5173/",
		ExposeStrategy: previewsettings.StrategySubdomain, ExposeKey: key,
		SandboxName: row.Name, Healthy: true, RegisteredAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	return hn, key, &row
}

func TestSubdomainInboundProxySecurityAndBehavior(t *testing.T) {
	var gotReq *http.Request
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/app/check" || r.URL.Path == "/redirect" {
			gotReq = r.Clone(r.Context())
		}
		if r.URL.Path == "/__grasp/preview-pick.js" {
			w.Header().Set("Content-Type", "application/javascript")
			_, _ = io.WriteString(w, "console.log('pick')")
			return
		}
		w.Header().Set("E2b-Traffic-Access-Token", "secret-token")
		w.Header().Set("Proxy-Authorization", "Basic leak")
		w.Header().Add("Set-Cookie", auth.CookieName+"=evil; Path=/")
		w.Header().Add("Set-Cookie", "app_sid=abc123; Domain=.preview-a.other.test; Path=/; HttpOnly")
		w.Header().Add("Set-Cookie", `prefs={"theme":"dark"}; Path=/`)
		w.Header().Add("Set-Cookie", "pri=1; path=/; DOMAIN=preview-a.other.test; Priority=High")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		w.Header().Set("Referrer-Policy", "unsafe-url")
		if r.URL.Path == "/redirect" {
			w.Header().Set("Location", "http://"+r.Host+"/after-login")
			w.WriteHeader(http.StatusFound)
			return
		}
		_, _ = io.WriteString(w, "ok:"+r.URL.Path)
	}))
	t.Cleanup(up.Close)

	hn, key, _ := seedExposedSubdomainHarness(t, "https://preview-a.other.test", "https://preview-b.third.test", up.URL)
	validHost := key + ".preview-a.other.test"

	checkPreviewHostIsolation(t, hn, key, validHost)

	// 3. Valid request: headers/cookies sanitized, Origin rewritten only for own origin, Set-Cookie Domain stripped.
	req := httptest.NewRequest(http.MethodGet, "/app/check", nil)
	req.Host = validHost
	req.Header.Set("Origin", "https://"+validHost)
	req.Header.Set("E2b-Sandbox-Id", "leak")
	req.Header.Set("X-E2b-Internal", "leak")
	req.Header.Set("Proxy-Authorization", "Basic leak")
	req.Header.Set("Forwarded", "for=1.2.3.4")
	req.Header.Set("X-Forwarded-Prefix", "/fake")
	req.Header.Set("Cookie", auth.CookieName+"=platform-secret; app_sid=abc123")
	w := serve(hn, req)
	if w.Code != http.StatusOK || w.Body.String() != "ok:/app/check" {
		t.Fatalf("valid subdomain request: %d %q", w.Code, w.Body.String())
	}
	if gotReq == nil {
		t.Fatal("upstream did not receive request")
	}
	if gotReq.Host != "127.0.0.1:5173" {
		t.Fatalf("upstream Host = %q, want %q", gotReq.Host, "127.0.0.1:5173")
	}
	if gotReq.Header.Get("Origin") != "http://127.0.0.1:5173" {
		t.Fatalf("own Origin not rewritten: %q", gotReq.Header.Get("Origin"))
	}
	if gotReq.Header.Get("X-Forwarded-Host") != validHost || gotReq.Header.Get("X-Forwarded-Proto") != "https" {
		t.Fatalf("forwarded headers wrong: host=%q proto=%q", gotReq.Header.Get("X-Forwarded-Host"), gotReq.Header.Get("X-Forwarded-Proto"))
	}
	for _, stripped := range []string{"E2b-Sandbox-Id", "X-E2b-Internal", "Proxy-Authorization", "Forwarded", "X-Forwarded-Prefix"} {
		if gotReq.Header.Get(stripped) != "" {
			t.Fatalf("request header %s leaked: %q", stripped, gotReq.Header.Get(stripped))
		}
	}
	if strings.Contains(gotReq.Header.Get("Cookie"), auth.CookieName) || !strings.Contains(gotReq.Header.Get("Cookie"), "app_sid=abc123") {
		t.Fatalf("unexpected upstream Cookie: %q", gotReq.Header.Get("Cookie"))
	}
	if w.Header().Get("E2b-Traffic-Access-Token") != "" || w.Header().Get("Proxy-Authorization") != "" {
		t.Fatalf("reserved response headers leaked: %v", w.Header())
	}
	for name, want := range map[string]string{"Referrer-Policy": "no-referrer", "X-Content-Type-Options": "nosniff", "Cache-Control": "no-store"} {
		if got := w.Header().Values(name); len(got) != 1 || got[0] != want {
			t.Fatalf("security header %s = %q, want exactly [%q]", name, got, want)
		}
	}
	setCookies := w.Header().Values("Set-Cookie")
	wantCookies := []string{
		"app_sid=abc123; Path=/; HttpOnly",
		`prefs={"theme":"dark"}; Path=/`,
		"pri=1; path=/; Priority=High",
	}
	if strings.Join(setCookies, "\n") != strings.Join(wantCookies, "\n") {
		t.Fatalf("Set-Cookie = %q, want %q (cf_session dropped, only Domain removed)", setCookies, wantCookies)
	}

	// 4. Foreign Origin must NOT be rewritten to upstream Origin.
	foreignReq := httptest.NewRequest(http.MethodGet, "/app/check", nil)
	foreignReq.Host = validHost
	foreignReq.Header.Set("Origin", "https://evil.example.net")
	_ = serve(hn, foreignReq)
	if gotReq.Header.Get("Origin") != "https://evil.example.net" {
		t.Fatalf("foreign Origin was wrongly rewritten: %q", gotReq.Header.Get("Origin"))
	}

	// 5. Location pointing at upstream host is rewritten to public origin.
	redirReq := httptest.NewRequest(http.MethodGet, "/redirect", nil)
	redirReq.Host = validHost
	wRedir := serve(hn, redirReq)
	if wRedir.Code != http.StatusFound || wRedir.Header().Get("Location") != "https://"+validHost+"/after-login" {
		t.Fatalf("redirect rewrite failed: %d loc=%q", wRedir.Code, wRedir.Header().Get("Location"))
	}

	checkPreviewGeneration(t, hn, validHost)
}

func checkPreviewHostIsolation(t *testing.T, hn *harness, key, validHost string) {
	t.Helper()
	// 1. Base host, unknown key, and malformed key must 404 and never reach /api/health or SPA.
	for _, host := range []string{"preview-a.other.test", "deadbeefdeadbeefdeadbeefdeadbeef.preview-a.other.test", "bad-key.preview-a.other.test"} {
		req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
		req.Host = host
		w := serve(hn, req)
		if w.Code != http.StatusNotFound {
			t.Fatalf("host %q on /api/health: got %d, want 404", host, w.Code)
		}
	}

	// 1b. A ticket host under a retired base_url (still routed here by old
	// wildcard DNS) must 404 rather than reach platform routes.
	for _, path := range []string{"/api/health", "/", "/login"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Host = key + ".preview-old.retired.test"
		if w := serve(hn, req); w.Code != http.StatusNotFound || w.Body.String() != "preview not found" {
			t.Fatalf("retired ticket host %s: got %d %q, want 404", path, w.Code, w.Body.String())
		}
	}

	// 1c. Platform trailing-slash redirects never apply to app paths.
	slashReq := httptest.NewRequest(http.MethodGet, "/api/health/", nil)
	slashReq.Host = validHost
	if w := serve(hn, slashReq); w.Code != http.StatusOK || w.Body.String() != "ok:/api/health/" {
		t.Fatalf("app path /api/health/ on preview host: %d %q, want upstream 200", w.Code, w.Body.String())
	}

	// 2. Cross-base ownership check: gateway A's key on gateway B's base_url must 404.
	crossReq := httptest.NewRequest(http.MethodGet, "/app/check", nil)
	crossReq.Host = key + ".preview-b.third.test"
	if w := serve(hn, crossReq); w.Code != http.StatusNotFound {
		t.Fatalf("cross-base ticket got %d, want 404", w.Code)
	}
}

func checkPreviewGeneration(t *testing.T, hn *harness, validHost string) {
	t.Helper()
	// 7. Generation mismatch returns 410 Gone.
	if err := hn.db.Model(&sandboxschema.Sandbox{}).Where("name = ?", sandboxtest.LocalID("e2b-sb-1")).Update("name", sandboxtest.LocalID("e2b-sb-2")).Error; err != nil {
		t.Fatal(err)
	}
	staleReq := httptest.NewRequest(http.MethodGet, "/app/check", nil)
	staleReq.Host = validHost
	if wStale := serve(hn, staleReq); wStale.Code != http.StatusGone {
		t.Fatalf("stale generation got %d, want 410", wStale.Code)
	}

	// 8. Non-running sandbox triggers EnsureRunningByName wake path (not blindly proxied).
	if err := hn.db.Model(&sandboxschema.Sandbox{}).Where("name = ?", sandboxtest.LocalID("e2b-sb-2")).Update("name", sandboxtest.LocalID("e2b-sb-1")).Error; err != nil {
		t.Fatal(err)
	}
	hn.fg.SetStatus(sandboxtest.LocalID("e2b-sb-1"), "stopped")
	wakeCtx, cancelWake := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancelWake()
	pausedReq := httptest.NewRequest(http.MethodGet, "/app/check", nil).WithContext(wakeCtx)
	pausedReq.Host = validHost
	if wPaused := serve(hn, pausedReq); wPaused.Code != http.StatusConflict && wPaused.Code != http.StatusGone {
		t.Fatalf("non-running sandbox must go through wake path (409/410), got %d", wPaused.Code)
	}
}

func TestSubdomainInboundWebSocketUpgrade(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !websocket.IsWebSocketUpgrade(r) {
			w.Header().Set("X-Grasp-Upstream", "5173")
			_, _ = io.WriteString(w, "ok")
			return
		}
		h := http.Header{"X-Grasp-Upstream": {"5173"}}
		conn, err := upgrader.Upgrade(w, r, h)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		mt, msg, err := conn.ReadMessage()
		if err == nil {
			_ = conn.WriteMessage(mt, msg)
		}
	}))
	t.Cleanup(up.Close)

	hn, key, _ := seedExposedSubdomainHarness(t, "https://preview-ws.other.test", "", up.URL)
	srv := httptest.NewServer(hn.r)
	t.Cleanup(srv.Close)

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/hmr"
	dialer := websocket.Dialer{}
	hdr := http.Header{
		"Host":   {key + ".preview-ws.other.test"},
		"Origin": {"https://" + key + ".preview-ws.other.test"},
	}
	// Dial via custom request Host header.
	conn, resp, err := dialer.Dial(wsURL, hdr)
	if err != nil {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		t.Fatalf("ws dial failed (status=%d): %v", status, err)
	}
	defer func() { _ = conn.Close() }()
	if err := conn.WriteMessage(websocket.TextMessage, []byte("ping-hmr")); err != nil {
		t.Fatal(err)
	}
	_, got, err := conn.ReadMessage()
	if err != nil || string(got) != "ping-hmr" {
		t.Fatalf("ws echo got %q err=%v", string(got), err)
	}
}

// A platform whose public_advertise host happens to start with a 32-hex label
// must keep serving platform routes; only other ticket-shaped hosts 404.
func TestPlatformHostShapedLikeTicketReachesPlatform(t *testing.T) {
	hn := newHarness(t)
	platformKey := strings.Repeat("a", 32)
	otherKey := strings.Repeat("b", 32)
	platformHost := platformKey + ".example.com"
	pol, _, err := preview.NewPolicy(previewsettings.PolicyOptions{
		PublicAdvertise: "https://" + platformHost,
		Connections:     []sandboxsettings.PreviewConnection{{ConnID: ""}},
	})
	if err != nil {
		t.Fatalf("NewPolicy: %v", err)
	}
	hn.h.Preview = previewtest.New(hn.db, hn.mgr, preview.Options{Policy: pol})
	hn.r = router.RouteInputs{}.Router(hn.h, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req.Host = platformHost
	if w := serve(hn, req); w.Code != http.StatusOK {
		t.Fatalf("platform host %s /api/health: got %d %q, want 200", platformHost, w.Code, w.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req.Host = otherKey + ".example.com"
	if w := serve(hn, req); w.Code != http.StatusNotFound || w.Body.String() != "preview not found" {
		t.Fatalf("other ticket host: got %d %q, want 404", w.Code, w.Body.String())
	}
}

func TestSubdomainPickerBelongsToRegistration(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/__grasp/") {
			t.Error("reserved route reached app")
		}
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'")
		_, _ = io.WriteString(w, "<html><body>app</body></html>")
	}))
	defer up.Close()
	hn, key, _ := seedExposedSubdomainHarness(t, "https://preview-a.other.test", "", up.URL)
	host := key + ".preview-a.other.test"
	hn.h.PublicAdvertise = "https://grasp.example.com"
	get := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Host = host
		return serve(hn, req)
	}
	w := get("/")
	if w.Code != http.StatusOK || w.Body.String() != "<html><body>app</body></html>" || w.Header().Get("Content-Security-Policy") != "default-src 'self'; object-src 'none'" {
		t.Fatalf("preview changed without picker: %d %q %v", w.Code, w.Body.String(), w.Header())
	}
	for _, path := range []string{"/__grasp/preview-pick.js", "/__grasp/embed-origin?sessionId=chat-sub&ticket=x"} {
		if got := get(path); got.Code != http.StatusNotFound {
			t.Fatalf("reserved path %s returned %d", path, got.Code)
		}
	}
	hn.h.WebEnabled = true
	hn.h.PageHarness = &mount.PageHarness{Script: []byte("window.__graspPreviewPick = true")}
	w = get("/")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "https://"+host+"/__grasp/preview-pick.js") || !strings.Contains(w.Header().Get("Content-Security-Policy"), "object-src 'none'") || !strings.Contains(w.Header().Get("Content-Security-Policy"), "https://grasp.example.com/embed/sessions/chat-sub/") {
		t.Fatalf("picker missing or unscoped %s %s", w.Body.String(), w.Header())
	}
	if w = get("/__grasp/preview-pick.js"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "__graspPreviewPick") {
		t.Fatal("picker unavailable")
	}
	if !strings.Contains(get("/").Body.String(), "data-grasp-web") {
		t.Fatal("missing embedded Web capability")
	}
	if w = get("/__grasp/embed-origin?sessionId=other&ticket=x"); w.Code != http.StatusNotFound {
		t.Fatal("foreign conversation")
	}
	hn.h.WebEnabled = false
	if w = get("/__grasp/embed-origin?sessionId=chat-sub&ticket=x"); w.Code != http.StatusNotFound {
		t.Fatal("headless preview exposed the drawer origin endpoint")
	}
	w = get("/")
	if !strings.Contains(w.Body.String(), "/__grasp/preview-pick.js") || strings.Contains(w.Body.String(), "data-grasp-web") ||
		strings.Contains(w.Header().Get("Content-Security-Policy"), "/embed") {
		t.Fatalf("headless script or policy: %s %s", w.Body, w.Header().Get("Content-Security-Policy"))
	}
}
