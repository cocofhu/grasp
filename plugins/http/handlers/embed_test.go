package handlers_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	previewsettings "github.com/cocofhu/grasp/plugins/preview/settings"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

const embedKey = "0123456789abcdef0123456789abcdef"
const embedDirectURL = "https://" + embedKey + ".apps.other.test/"

func embedSelected() bool {
	return plugintest.Selected("web") && plugintest.Selected("page-harness")
}

func assertEmbedRouteAbsent(t *testing.T, w *httptest.ResponseRecorder, path string) {
	t.Helper()
	// A mounted handler can also return 404 for an unknown resource.
	if w.Code != http.StatusNotFound || w.Body.String() != "not found: "+path {
		t.Fatalf("expected unmounted %s, got %d %q", path, w.Code, w.Body.String())
	}
}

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
		if !embedSelected() || (strings.HasSuffix(path, "/artifacts") && !plugintest.Selected("artifact")) {
			assertEmbedRouteAbsent(t, w, path)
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
	const unknown = "/embed/sessions/unknown/chat"
	w := hn.doEmbed(http.MethodGet, unknown, nil, nil)
	if !embedSelected() {
		assertEmbedRouteAbsent(t, w, unknown)
		return
	}
	if csp := w.Header().Get("Content-Security-Policy"); csp != "frame-ancestors 'none'" {
		t.Fatalf("unknown session csp: %q", csp)
	}
}

func seedDirectPreview(t *testing.T, hn *harness, sessionID string) {
	t.Helper()
	preview := hn.agentPreview()
	hn.h.Preview = preview
	if err := hn.agents.Save(agentapi.Agent{Name: "frame-agent", AcpBackend: clicatalog.BackendCursor, Capabilities: &grants.AgentCapabilities{Tools: []string{grants.ToolSetPreview}}}); err != nil {
		t.Fatal(err)
	}
	project := "embed-page"
	sb := sandboxschema.Sandbox{Name: sandboxtest.LocalID("sb-" + sessionID), ProjectID: project, ProjectOwner: "admin", Status: sandboxstate.SandboxStatusRunning}
	seedM4HTTPRows(t, hn, &sb)
	seedM4HTTPRows(t, hn, &conversationschema.Conversation{ID: sessionID, UserID: "admin", AgentName: "frame-agent", ProjectID: project, SpaceID: "root", SandboxID: sb.ID, Status: sessionstate.Running})
	if err := preview.ReplacePreview(t.Context(), previewtypes.PreviewPort{
		SessionID: sessionID, Port: 18080, ProxyURL: "/preview/" + sessionID + "/18080/", Label: "Direct", SandboxName: sb.Name,
		Healthy: true, RegisteredAt: time.Now(),
		ExposeStrategy: previewsettings.StrategySubdomain, ExposeKey: embedKey,
	}); err != nil {
		t.Fatal(err)
	}
}
