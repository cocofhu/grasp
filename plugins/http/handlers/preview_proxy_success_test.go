package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

// closeNotifyRecorder wraps httptest.ResponseRecorder so httputil.ReverseProxy
// can type-assert http.CloseNotifier (required by gin's ResponseWriter).
type closeNotifyRecorder struct {
	*httptest.ResponseRecorder
	notify chan bool
}

func (c *closeNotifyRecorder) CloseNotify() <-chan bool { return c.notify }

func TestPreviewProxySuccess(t *testing.T) {
	hn := newHarness(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" { // Endpoint health check.
			return
		}
		if _, err := r.Cookie(auth.CookieName); err != http.ErrNoCookie {
			t.Error("the preview app received the workspace session cookie")
		}
		if cookie, err := r.Cookie("app_session"); err != nil || cookie.Value != "app-fixture" {
			t.Error("the preview app did not receive its own cookie")
		}
		if r.Header.Get("Authorization") != "Bearer app-token" {
			t.Error("the preview app did not receive its own Authorization header")
		}
		http.SetCookie(w, &http.Cookie{Name: auth.CookieName, Value: "preview-fixture", Path: "/"})
		http.SetCookie(w, &http.Cookie{Name: "app_session", Value: "app-updated", Path: "/"})
		w.Header().Set("Access-Control-Allow-Origin", "https://app.example")
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<!doctype html><html><head></head><body><a href="/x">x</a></body></html>`))
	}))
	t.Cleanup(up.Close)

	name := sandboxtest.LocalID("proxy")
	seedPreviewOwner(t, hn, name, "chat-px")
	hn.fg.RuntimeBinding = "launch-preview"
	hn.fg.Seed(name)
	hn.fg.SetEndpoints(name, map[string]string{"9090": up.Listener.Addr().String()})
	preview := newPreviewFixture(hn.db, hn.h.Sbx.Manager())
	hn.h.Preview = preview
	_ = preview.ReplacePreview(t.Context(), previewtypes.PreviewPort{
		SessionID: "chat-px", Port: 9090, Label: "web",
		SandboxName: name, Healthy: true, RegisteredAt: time.Now(),
	})

	w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder(), notify: make(chan bool)}
	req := httptest.NewRequest(http.MethodGet, "/preview/chat-px/9090/index.html", nil)
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
	req.AddCookie(&http.Cookie{Name: "app_session", Value: "app-fixture"})
	req.Header.Set("Authorization", "Bearer app-token")
	req.Header.Set("Origin", "null")
	hn.r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("proxy: %d %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if strings.Contains(body, `src="/preview-pick.js"`) != plugintest.Selected("page-harness") ||
		strings.Contains(body, "data-grasp-web") != embedSelected() {
		t.Fatal("preview script does not match the product")
	}
	if !strings.Contains(body, `/preview/chat-px/9090/`) {
		t.Fatalf("expected rewritten html: %s", body)
	}
	if !strings.Contains(body, `"localStorage","sessionStorage"`) {
		t.Fatalf("expected the storage shim in the document head: %s", body)
	}
	cookies := map[string]string{}
	for _, cookie := range w.Result().Cookies() {
		cookies[cookie.Name] = cookie.Value
	}
	if _, ok := cookies[auth.CookieName]; ok || cookies["app_session"] != "app-updated" {
		t.Fatalf("the preview must update only its own cookies: %v", cookies)
	}
	if got := w.Header().Get("Content-Security-Policy"); got != "sandbox allow-scripts allow-forms allow-popups allow-modals allow-downloads" {
		t.Fatalf("the preview response was not isolated from the workspace origin: %q", got)
	}
	if got := w.Header().Values("Access-Control-Allow-Origin"); len(got) != 1 || got[0] != "null" {
		t.Fatalf("opaque preview requests need one Access-Control-Allow-Origin: %v", got)
	}
}

func TestPreviewProxyAnswersOpaqueOriginPreflight(t *testing.T) {
	hn := newHarness(t)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodOptions, "/preview/chat-px/9090/api/items", nil)
	req.Header.Set("Origin", "null")
	req.Header.Set("Access-Control-Request-Method", "PATCH")
	req.Header.Set("Access-Control-Request-Headers", "x-csrf-token, content-type")
	hn.r.ServeHTTP(w, req)
	if w.Code != http.StatusNoContent {
		t.Fatalf("preflight: %d", w.Code)
	}
	if w.Header().Get("Access-Control-Allow-Origin") != "null" ||
		w.Header().Get("Access-Control-Allow-Credentials") != "true" ||
		w.Header().Get("Access-Control-Allow-Headers") != "x-csrf-token, content-type" ||
		!strings.Contains(w.Header().Get("Access-Control-Allow-Methods"), "PATCH") {
		t.Fatalf("preflight headers: %v", w.Header())
	}
}

func TestPreviewProxyNotRegistered(t *testing.T) {
	hn := newHarness(t)
	preview := newPreviewFixture(hn.db, nil)
	hn.h.Preview = preview

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/preview/run-x/9090/", nil)
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
	hn.r.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("want 404 got %d %s", w.Code, w.Body.String())
	}
}

func TestPreviewProxyRejectsIncompleteRegistration(t *testing.T) {
	hn := newHarness(t)
	preview := newPreviewFixture(hn.db, hn.mgr)
	hn.h.Preview = preview
	stale := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("preview proxy used the public URL as a Runtime address")
	}))
	defer stale.Close()
	rec := previewtypes.PreviewPort{SessionID: "chat", Port: 9090, URL: stale.URL, Healthy: true}
	check := func(status int) {
		t.Helper()
		if err := preview.ReplacePreview(t.Context(), rec); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodGet, "/preview/chat/9090/", nil)
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
		if w := serve(hn, req); w.Code != status {
			t.Fatalf("proxy returned %d, want %d", w.Code, status)
		}
	}
	check(http.StatusNotFound)
	rec.SandboxName = sandboxtest.LocalID("offline")
	seedPreviewOwner(t, hn, rec.SandboxName, rec.SessionID)
	hn.h.Sbx = nil
	check(http.StatusServiceUnavailable)
}

func seedPreviewOwner(t *testing.T, hn *harness, name, sessionID string) {
	t.Helper()
	project := "preview-project"
	row := sandboxschema.Sandbox{Name: name, ProjectID: project, ProjectOwner: "admin", Status: "running"}
	if err := hn.db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	if err := hn.db.Create(&conversationschema.Conversation{ID: sessionID, UserID: "admin", ProjectID: project, SandboxID: row.ID, Status: sessionstate.Running}).Error; err != nil {
		t.Fatal(err)
	}
}
