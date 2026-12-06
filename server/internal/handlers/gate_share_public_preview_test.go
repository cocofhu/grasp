package handlers_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/browser"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/services"
)

func TestPublicPreviewAPIProxyAllowsSameOriginFraming(t *testing.T) {
	hn := newHarness(t)
	seedAppPreviewReview(t, hn, "run-ap-api", "preview_api")

	created := parseJSON(t, hn.do(http.MethodPost, "/api/runs/run-ap-api/nodes/preview_api/share-link", map[string]any{"permissionPreset": "full", "ttlTier": "24h"}))
	url, _ := created["url"].(string)
	token := strings.TrimPrefix(url[strings.Index(url, "#t="):], "#t=")

	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
		_, _ = w.Write([]byte(`<!doctype html><html><head></head><body>api-ok</body></html>`))
	}))
	t.Cleanup(up.Close)

	preview := services.NewPreviewService(hn.db, hn.mgr)
	hn.h.Preview = preview
	hn.host.SetPreviewStore(preview)
	hn.host.SetPreviewSandboxOps(preview)
	var run models.Run
	if err := hn.db.Where("id = ?", "run-ap-api").First(&run).Error; err != nil {
		t.Fatal(err)
	}
	if n := run.Graph.FindNode("preview_api"); n != nil {
		n.Config = map[string]any{"direct_preview": true}
	}
	if err := hn.db.Save(&run).Error; err != nil {
		t.Fatal(err)
	}
	sb := models.Sandbox{Name: "sb-run-ap-api", RunID: "run-ap-api", NodeID: "preview_api", Purpose: "run", Status: "running"}
	if err := hn.db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	hn.fg.Seed(sb.Name)
	hn.fg.SetEndpoints(sb.Name, map[string]string{"8080": strings.TrimPrefix(up.URL, "http://")})
	_ = preview.ReplacePreview(mcp.PreviewPort{
		RunID: "run-ap-api", NodeID: "preview_api", Port: 8080, Label: "API · 8080", SandboxName: "sb-run-ap-api",
		Host: up.URL, Healthy: true, RegisteredAt: time.Now(),
		Mode: "direct", DirectURL: "http://127.0.0.1:8080/",
	})

	ticketRes := parseJSON(t, hn.doPublic(http.MethodPost, "/public/approvals/preview-ticket", map[string]any{
		"port": 8080, "purpose": "api",
	}, map[string]string{
		headerShareToken:   token,
		headerShareRequest: "1",
		"Origin":           "http://" + publicHost,
	}))
	if ticketRes["status"] != string(models.ShareLinkStateActive) {
		t.Fatalf("ticket: %+v", ticketRes)
	}
	ticket, _ := ticketRes["ticket"].(string)
	if ticket == "" {
		t.Fatalf("missing ticket: %+v", ticketRes)
	}

	w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder(), notify: make(chan bool)}
	req := httptest.NewRequest(http.MethodGet, "/public/approvals/preview-api/"+ticket+"/", nil)
	req.Host = publicHost
	hn.r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("proxy: %d %s", w.Code, w.Body.String())
	}
	if got := w.Header().Get("X-Frame-Options"); strings.EqualFold(got, "DENY") {
		t.Fatalf("API proxy must not set X-Frame-Options DENY, got %q", got)
	}
	csp := strings.ToLower(w.Header().Get("Content-Security-Policy"))
	if strings.Contains(csp, "frame-ancestors 'none'") || strings.Contains(csp, `frame-ancestors "none"`) {
		t.Fatalf("API proxy must not keep frame-ancestors none: %q", csp)
	}
	if !strings.Contains(csp, "frame-ancestors 'self'") {
		t.Fatalf("API proxy should allow same-origin framing, csp=%q", csp)
	}
	if !strings.Contains(w.Body.String(), "api-ok") {
		t.Fatalf("expected upstream body: %s", w.Body.String())
	}
}

type nopVNCExec struct{}

func (nopVNCExec) Exec(context.Context, string, time.Duration, ...string) (string, error) {
	return "", nil
}

// A share viewer watches the node's sandbox desktop, so the VNC ticket needs
// no registered port, and the socket resolves the sandbox from the run/node.
func TestPublicPreviewVNCTicketWatchesNodeSandbox(t *testing.T) {
	hn := newHarness(t)
	seedAppPreviewReview(t, hn, "run-ap-vnc", "preview_vnc")
	hn.h.Preview = services.NewPreviewService(hn.db, nil)
	hn.h.Browser = browser.New(nopVNCExec{}, browser.Config{})

	created := parseJSON(t, hn.do(http.MethodPost, "/api/runs/run-ap-vnc/nodes/preview_vnc/share-link", map[string]any{"permissionPreset": "full", "ttlTier": "24h"}))
	url, _ := created["url"].(string)
	token := strings.TrimPrefix(url[strings.Index(url, "#t="):], "#t=")
	headers := map[string]string{
		headerShareToken:   token,
		headerShareRequest: "1",
		"Origin":           "http://" + publicHost,
	}

	apiRes := hn.doPublic(http.MethodPost, "/public/approvals/preview-ticket", map[string]any{"purpose": "api"}, headers)
	if apiRes.Code != http.StatusBadRequest {
		t.Fatalf("api ticket without port: %d %s", apiRes.Code, apiRes.Body.String())
	}

	ticketRes := parseJSON(t, hn.doPublic(http.MethodPost, "/public/approvals/preview-ticket", map[string]any{"purpose": "vnc"}, headers))
	if ticketRes["status"] != string(models.ShareLinkStateActive) || ticketRes["wsPath"] != "/public/approvals/preview-vnc/ws" {
		t.Fatalf("vnc ticket: %+v", ticketRes)
	}
	ticket, _ := ticketRes["ticket"].(string)

	open := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/public/approvals/preview-vnc/ws?ticket="+ticket, nil)
		req.Host = publicHost
		hn.r.ServeHTTP(w, req)
		return w
	}
	if w := open(); w.Code != http.StatusNotFound {
		t.Fatalf("no sandbox yet: %d %s", w.Code, w.Body.String())
	}

	if err := hn.db.Create(&models.Sandbox{
		Name: "sb-ap-vnc", RunID: "run-ap-vnc", NodeID: "preview_vnc", Purpose: "run", Status: "running",
	}).Error; err != nil {
		t.Fatal(err)
	}
	hn.fg.Seed("sb-ap-vnc")
	hn.fg.SetStatus("sb-ap-vnc", "stopped")
	if w := open(); w.Code != http.StatusGone {
		t.Fatalf("stopped sandbox: %d %s", w.Code, w.Body.String())
	}
}
