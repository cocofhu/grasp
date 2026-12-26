package handlers_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/plugintest"
	previewsettings "github.com/cocofhu/grasp/plugins/agent-loop/preview/settings"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

const embedKey = "0123456789abcdef0123456789abcdef"
const embedDirectURL = "https://" + embedKey + ".apps.other.test/"

func (hn *harness) doEmbed(method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(method, path, bytes.NewReader(b))
	req.Host = publicHost
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	hn.r.ServeHTTP(w, req)
	return w
}

func redeemHeaders() map[string]string {
	return map[string]string{"X-Grasp-Embed": "1", "Origin": "http://" + publicHost}
}

func redeem(t *testing.T, hn *harness, ticket string) map[string]any {
	t.Helper()
	w := hn.doEmbed(http.MethodPost, "/embed-api/session", map[string]any{"ticket": ticket}, redeemHeaders())
	if w.Code != http.StatusOK {
		t.Fatalf("redeem: %d %s", w.Code, w.Body.String())
	}
	return parseJSON(t, w)
}

func bearerHeader(token string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + token}
}

func TestHeadlessRejectsStaleEmbedDelivery(t *testing.T) {
	hn := newHarness(t)
	const id = "headless"
	seedDirectPreview(t, hn, id)
	t.Chdir(t.TempDir())
	if err := os.MkdirAll("web/dist", 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("web/dist/index.html", []byte("stale-web-assets"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Web with no Page Harness may still serve independent embedded pages.
	hn.h.PageHarness = nil
	page := "/embed/sessions/" + id + "/chat"
	if got := hn.doEmbed(http.MethodGet, page, nil, nil); got.Code != http.StatusOK || got.Body.String() != "stale-web-assets" {
		t.Fatalf("Web embed without Page Harness: %d %s", got.Code, got.Body)
	}
	hn.h.WebEnabled = false
	for _, kind := range []string{"chat", "artifacts", "image", "demo"} {
		if got := hn.doEmbed(http.MethodGet, "/embed/sessions/"+id+"/"+kind, nil, nil); got.Code != http.StatusNotFound || strings.Contains(got.Body.String(), "stale-web-assets") {
			t.Fatalf("headless %s: %d %s", kind, got.Code, got.Body)
		}
	}
	for _, path := range []string{"/embed-api/origin/" + id, "/embed-api/conversations/" + id, "/embed-api/conversations/" + id + "/chat"} {
		if got := hn.doEmbed(http.MethodGet, path, nil, nil); got.Code != http.StatusNotFound {
			t.Fatalf("headless %s: %d %s", path, got.Code, got.Body)
		}
	}
	if got := hn.do(http.MethodPost, "/api/conversations/"+id+"/embed-ticket", nil); got.Code != http.StatusNotFound {
		t.Fatalf("headless ticket: %d %s", got.Code, got.Body)
	}
	if got := hn.doEmbed(http.MethodPost, "/embed-api/session", map[string]any{"ticket": "stale"}, redeemHeaders()); got.Code != http.StatusNotFound {
		t.Fatalf("headless redemption: %d %s", got.Code, got.Body)
	}
}

func TestEmbedChatPageFrameAncestors(t *testing.T) {
	hn := newHarness(t)
	seedDirectPreview(t, hn, "chat-emb-page")

	for _, path := range []string{
		"/embed/sessions/chat-emb-page/chat",
		"/embed/sessions/chat-emb-page/artifacts",
		"/embed/sessions/chat-emb-page/image",
		"/embed/sessions/chat-emb-page/demo",
	} {
		w := hn.doEmbed(http.MethodGet, path, nil, nil)
		if strings.HasSuffix(path, "/artifacts") && !plugintest.Selected("artifact") {
			if w.Code != http.StatusNotFound {
				t.Fatal("artifact route still mounted")
			}
			continue
		}
		if w.Code != http.StatusOK {
			t.Fatalf("%s page: %d", path, w.Code)
		}
		if csp := w.Header().Get("Content-Security-Policy"); csp != "frame-ancestors "+strings.TrimSuffix(embedDirectURL, "/") {
			t.Fatalf("%s csp: %q", path, csp)
		}
		if w.Header().Get("X-Frame-Options") != "" {
			t.Fatalf("%s must not set X-Frame-Options", path)
		}
	}
	w := hn.doEmbed(http.MethodGet, "/embed/sessions/unknown/chat", nil, nil)
	if csp := w.Header().Get("Content-Security-Policy"); csp != "frame-ancestors 'none'" {
		t.Fatalf("unknown session csp: %q", csp)
	}
}

func seedDirectPreview(t *testing.T, hn *harness, sessionID string) {
	t.Helper()
	preview := hn.agentPreview()
	hn.h.Preview = preview
	hn.host.SetPreviewStore(preview)
	hn.host.SetPreviewSandboxOps(preview)
	if err := hn.agents.Save(agentapi.Agent{Name: "frame-agent", AcpBackend: clicatalog.BackendCursor, Capabilities: &grants.AgentCapabilities{Tools: []string{grants.ToolSetPreview}}}); err != nil {
		t.Fatal(err)
	}
	project := "embed-page"
	sb := sandboxschema.Sandbox{Name: sandboxtest.LocalID("sb-" + sessionID), ProjectID: project, ProjectOwner: "admin", Status: sandboxstate.SandboxStatusRunning}
	seedM4HTTPRows(t, hn, &sb)
	seedM4HTTPRows(t, hn, &conversationschema.Conversation{ID: sessionID, UserID: "admin", AgentName: "frame-agent", ProjectID: project, SpaceID: "root", SandboxID: sb.ID, Status: sessionstate.Running})
	if err := preview.ReplacePreview(t.Context(), mcp.PreviewPort{
		SessionID: sessionID, Port: 18080, ProxyURL: "/preview/" + sessionID + "/18080/", Label: "Direct", SandboxName: sb.Name,
		Healthy: true, RegisteredAt: time.Now(),
		ExposeStrategy: previewsettings.StrategySubdomain, ExposeKey: embedKey,
	}); err != nil {
		t.Fatal(err)
	}
}
