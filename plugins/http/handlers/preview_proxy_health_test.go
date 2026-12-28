package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

func TestPreviewProxySandboxRecycled(t *testing.T) {
	hn := newHarness(t)
	preview := newPreviewFixture(hn.db, hn.h.Sbx.Manager())
	hn.h.Preview = preview
	hn.fg.RuntimeBinding = "launch-preview"
	hn.fg.Seed(sandboxtest.LocalID("sb-dead"))
	hn.fg.SetStatus(sandboxtest.LocalID("sb-dead"), "stopped")
	_ = preview.ReplacePreview(t.Context(), previewtypes.PreviewPort{
		SessionID: "run-d", Port: 3000,
		SandboxName: sandboxtest.LocalID("sb-dead"), RegisteredAt: time.Now(),
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/preview/run-d/3000/", nil)
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
	hn.r.ServeHTTP(w, req)
	if w.Code != http.StatusGone {
		t.Fatalf("want gone got %d %s", w.Code, w.Body.String())
	}
}

func TestPreviewProxyUnhealthy(t *testing.T) {
	hn := newHarness(t)
	preview := newPreviewFixture(hn.db, hn.h.Sbx.Manager())
	hn.h.Preview = preview
	seedPreviewOwner(t, hn, sandboxtest.LocalID("sb-uh"), "run-u")
	hn.fg.RuntimeBinding = "launch-preview"
	hn.fg.Seed(sandboxtest.LocalID("sb-uh"))
	hn.fg.SetEndpoints(sandboxtest.LocalID("sb-uh"), map[string]string{
		"session": "127.0.0.1:34567",
		"3000":    "127.0.0.1:1", // closed port → probe fail
	})
	_ = preview.ReplacePreview(t.Context(), previewtypes.PreviewPort{
		SessionID: "run-u", Port: 3000, Healthy: true,
		SandboxName: sandboxtest.LocalID("sb-uh"), RegisteredAt: time.Now(),
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/preview/run-u/3000/", nil)
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
	hn.r.ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("want 503 got %d %s", w.Code, w.Body.String())
	}
	if current, err := preview.ActivePreview("run-u"); err != nil || current == nil || current.Healthy {
		t.Fatalf("failed probe did not update the registration: %+v %v", current, err)
	}
}
