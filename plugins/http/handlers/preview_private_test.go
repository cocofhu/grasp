package handlers_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func seedPrivatePathPreview(t *testing.T, hn *harness, upstream string) uint {
	t.Helper()
	preview := newPreviewFixture(hn.db, hn.h.Sbx.Manager())
	hn.h.Preview = preview
	project := "project"
	row := sandboxschema.Sandbox{Name: sandboxtest.LocalID("private-sandbox"), ProjectID: project, ProjectOwner: "admin", Status: "running"}
	if err := hn.db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	if err := hn.db.Create(&conversationschema.Conversation{ID: "private-session", UserID: "admin", ProjectID: project, SandboxID: row.ID, Status: sessionstate.Running}).Error; err != nil {
		t.Fatal(err)
	}
	hn.fg.RuntimeBinding = "launch-preview"
	hn.fg.Seed(row.Name)
	hn.fg.SetEndpoints(row.Name, map[string]string{
		"5174": strings.TrimPrefix(upstream, "http://"),
	})
	if err := preview.ReplacePreview(t.Context(), previewtypes.PreviewPort{
		SessionID: "private-session", Kind: previewtypes.PreviewPortKindPort, Port: 5174,
		ProxyURL:    "/preview/private-session/5174/",
		SandboxName: row.Name, Healthy: true, RegisteredAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	return row.ID
}

func TestClosingSiblingKeepsProjectPreviewReachable(t *testing.T) {
	hn := newHarness(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "still running")
	}))
	t.Cleanup(up.Close)
	id := seedPrivatePathPreview(t, hn, up.URL)
	seedM4HTTPRows(t, hn, &conversationschema.Conversation{
		ID: "sibling", UserID: "admin", ProjectID: "project", SandboxID: id, Status: sessionstate.Running,
	})
	if res := hn.do(http.MethodPost, "/api/conversations/sibling/close", nil); res.Code != http.StatusOK {
		t.Fatalf("close sibling: %d %s", res.Code, res.Body)
	}
	req := httptest.NewRequest(http.MethodGet, "/preview/private-session/5174/", nil)
	if res := serve(hn, req); res.Code != http.StatusOK || res.Body.String() != "still running" {
		t.Fatalf("preview after closing sibling: %d %s", res.Code, res.Body)
	}
}

func TestPrivatePathPreviewStripsProviderHeadersAndChecksUpstream(t *testing.T) {
	hn := newHarness(t)
	seen := make(chan *http.Request, 1)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/x" {
			seen <- r.Clone(r.Context())
		}
		w.Header().Set("E2b-Traffic-Access-Token", "provider-secret")
		_, _ = io.WriteString(w, r.URL.Path)
	}))
	t.Cleanup(up.Close)
	seedPrivatePathPreview(t, hn, up.URL)

	active, err := hn.h.Preview.ActivePreview("private-session")
	if err != nil || active == nil || active.ProxyURL != "/preview/private-session/5174/" || active.DirectURL != "" {
		t.Fatalf("private preview must be served by the path proxy only: %+v", active)
	}

	req := httptest.NewRequest(http.MethodGet, "/preview/private-session/5174/api/x", nil)
	req.Header.Set("E2b-Traffic-Access-Token", "provider-secret")
	req.Header.Set("X-E2b-Sandbox-Id", "provider-id")
	req.Header.Set("Proxy-Authorization", "Basic secret")
	req.Header.Set("Authorization", "Bearer app-secret")
	w := serve(hn, req)
	if w.Code != http.StatusOK || w.Body.String() != "/api/x" || w.Header().Get("E2b-Traffic-Access-Token") != "" {
		t.Fatalf("private path proxy: %d %q %v", w.Code, w.Body.String(), w.Header())
	}
	got := <-seen
	if got.Header.Get("E2b-Traffic-Access-Token") != "" || got.Header.Get("X-E2b-Sandbox-Id") != "" ||
		got.Header.Get("Proxy-Authorization") != "" || got.Header.Get("Authorization") != "Bearer app-secret" {
		t.Fatalf("request headers leaked or app headers lost: %v", got.Header)
	}

	if err := hn.db.Model(&sandboxschema.Sandbox{}).Where("name = ?", sandboxtest.LocalID("private-sandbox")).Update("name", sandboxtest.LocalID("next-generation")).Error; err != nil {
		t.Fatal(err)
	}
	if w := serve(hn, httptest.NewRequest(http.MethodGet, "/preview/private-session/5174/", nil)); w.Code != http.StatusGone {
		t.Fatalf("old sandbox generation remained reachable: %d", w.Code)
	}
}

func serve(hn *harness, req *http.Request) *httptest.ResponseRecorder {
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
	w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder(), notify: make(chan bool)}
	hn.r.ServeHTTP(w, req)
	return w.ResponseRecorder
}
