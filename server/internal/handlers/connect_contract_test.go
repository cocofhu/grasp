package handlers_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	auth "github.com/cocofhu/grasp/internal/identity/httpapi"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
)

func TestSandboxConnectContract(t *testing.T) {
	hn := newHarness(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Transport-Method", r.Method)
		w.Header().Set("X-Transport-URI", r.URL.RequestURI())
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, "upstream fixture\n")
	}))
	t.Cleanup(upstream.Close)
	address := upstream.Listener.Addr().String()
	_, portText, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	const name = "m4-transport-proxy"
	hn.fg.Seed(name)
	hn.fg.SetEndpoints(name, map[string]string{"ide": address, "session": address})
	seedM4HTTPRows(t, hn, &models.Sandbox{
		ID: 532, Name: name, Purpose: models.SandboxPurposeRun,
		Status: models.SandboxStatusRunning, CodeServerPort: port, ACPPort: port,
	})
	server := httptest.NewServer(hn.r)
	t.Cleanup(server.Close)
	client := server.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	const suffix = "/nested/resource?q=a%2Fb"
	for _, prefix := range []string{"/sandbox/532", "/sandbox-bridge/532"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodConnect, server.URL+prefix+suffix, nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if location := response.Header.Get("Location"); response.StatusCode != http.StatusFound || location != "/login?redirect="+url.QueryEscape(prefix+suffix) {
			t.Fatalf("anonymous sandbox proxy: status=%d location=%q", response.StatusCode, location)
		}

		req, err = http.NewRequestWithContext(ctx, http.MethodConnect, server.URL+prefix+suffix, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
		response, err = client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if err != nil || response.StatusCode != http.StatusBadGateway ||
			response.Header.Get("X-Transport-Method") != "" ||
			!strings.HasPrefix(response.Header.Get("Content-Type"), "text/html") ||
			!strings.Contains(string(body), "client sent unsupported CONNECT request") {
			t.Fatalf("CONNECT %s: %d %v %s", prefix, response.StatusCode, response.Header, body)
		}
		t.Logf("CONNECT sandbox %s authenticated=%d anonymous=302 upstream=unsent content=%q", prefix, response.StatusCode, response.Header.Get("Content-Type"))
	}
}

func TestMountedPreviewConnectContract(t *testing.T) {
	hn := newHarness(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("CONNECT reached the stock proxy upstream: %s", r.Method)
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(upstream.Close)
	preview := newPreviewFixture(hn.db, nil)
	hn.h.Preview = preview
	hn.host.SetPreviewStore(preview)
	if err := preview.ReplacePreview(mcp.PreviewPort{
		RunID: "connect", NodeID: "n1", Port: 9191, Label: "preview", Host: upstream.URL,
		Healthy: true, RegisteredAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(hn.r)
	t.Cleanup(server.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	for suffix, expected := range map[string]int{
		"/9191/nested":    http.StatusBadGateway,
		"/invalid/nested": http.StatusBadRequest,
		"/9192/nested":    http.StatusNotFound,
	} {
		req, err := http.NewRequestWithContext(ctx, http.MethodConnect, server.URL+"/preview/connect/n1"+suffix, nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if err != nil || response.StatusCode != expected || !strings.HasPrefix(response.Header.Get("Content-Type"), "text/plain") {
			t.Fatalf("preview %s CONNECT: %d %v %q (%v)", suffix, response.StatusCode, response.Header, body, err)
		}
		if expected == http.StatusBadGateway && string(body) != "preview upstream unreachable" {
			t.Fatalf("preview CONNECT body: %q", body)
		}
		t.Logf("CONNECT preview %s status=%d type=%q body=%q", suffix, response.StatusCode, response.Header.Get("Content-Type"), body)
	}
}

func TestTicketedPreviewConnectContract(t *testing.T) {
	hn := newHarness(t)
	seedAppPreviewReview(t, hn, "run-ap-api", "preview_api")

	created := parseJSON(t, hn.do(http.MethodPost, "/api/runs/run-ap-api/nodes/preview_api/share-link", map[string]any{"permissionPreset": "full", "ttlTier": "24h"}))
	shareURL, _ := created["url"].(string)
	_, token, ok := strings.Cut(shareURL, "#t=")
	if !ok || token == "" {
		t.Fatal("share link is missing its token")
	}

	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect {
			t.Errorf("CONNECT reached the upstream")
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
		_, _ = w.Write([]byte(`<!doctype html><html><head></head><body>api-ok</body></html>`))
	}))
	t.Cleanup(up.Close)

	preview := newPreviewFixture(hn.db, hn.mgr)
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
	sb := models.Sandbox{Name: "sb-run-ap-api", RunID: "run-ap-api", NodeID: "preview_api", Purpose: models.SandboxPurposeRun, Status: models.SandboxStatusRunning}
	if err := hn.db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	hn.fg.Seed(sb.Name)
	hn.fg.SetEndpoints(sb.Name, map[string]string{"8080": strings.TrimPrefix(up.URL, "http://")})
	if err := preview.ReplacePreview(mcp.PreviewPort{
		RunID: "run-ap-api", NodeID: "preview_api", Port: 8080, Label: "API · 8080", SandboxName: "sb-run-ap-api",
		Host: up.URL, Healthy: true, RegisteredAt: time.Now(),
		Mode: "direct", DirectURL: "http://127.0.0.1:8080/",
	}); err != nil {
		t.Fatal(err)
	}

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
	req := httptest.NewRequest(http.MethodConnect, "/public/approvals/preview-api/"+ticket+"/nested", nil)
	req.Host = publicHost
	hn.r.ServeHTTP(w, req)

	if w.Code != http.StatusBadGateway || w.Header().Get("Cache-Control") != "no-store" ||
		!strings.Contains(w.Body.String(), "upstream_unavailable") {
		t.Fatalf("public CONNECT: %d %v %s", w.Code, w.Header(), w.Body.String())
	}
	t.Logf("CONNECT public valid status=%d cache=%q body=%q", w.Code, w.Header().Get("Cache-Control"), w.Body.String())
	invalid := httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodConnect, "/public/approvals/preview-api/unused/nested", nil)
	req.Host = publicHost
	hn.r.ServeHTTP(invalid, req)
	if invalid.Code != http.StatusUnauthorized || !strings.Contains(invalid.Body.String(), "preview_ticket_invalid") ||
		invalid.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("public CONNECT invalid ticket: %d %v %s", invalid.Code, invalid.Header(), invalid.Body.String())
	}
	t.Logf("CONNECT public invalid status=%d cache=%q body=%q", invalid.Code, invalid.Header().Get("Cache-Control"), invalid.Body.String())

	hn.fg.SetEndpoints(sb.Name, map[string]string{"8080": "127.0.0.1:1"})
	unhealthy := httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodConnect, "/public/approvals/preview-api/"+ticket+"/nested", nil)
	req.Host = publicHost
	hn.r.ServeHTTP(unhealthy, req)
	if unhealthy.Code != http.StatusServiceUnavailable || !strings.HasPrefix(unhealthy.Header().Get("Content-Type"), "text/plain") || unhealthy.Body.String() != "preview service unavailable" || unhealthy.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("public CONNECT unhealthy preview: %d %v %q", unhealthy.Code, unhealthy.Header(), unhealthy.Body.String())
	}
	t.Logf("CONNECT public unhealthy status=%d type=%q cache=%q body=%q", unhealthy.Code, unhealthy.Header().Get("Content-Type"), unhealthy.Header().Get("Cache-Control"), unhealthy.Body.String())
}
