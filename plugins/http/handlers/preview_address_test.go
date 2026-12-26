package handlers_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/mcp/host/mcptest"
	"github.com/cocofhu/grasp/plugins/preview"
	previewsettings "github.com/cocofhu/grasp/plugins/preview/settings"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	sandboxsettings "github.com/cocofhu/grasp/plugins/sandbox/settings"
)

const appEntry = "/shop/a%2Fb/%E8%8C%B6?tag=a%2Bb&tag=x+y&empty=&next=%2Fcart%3Fn%3D1&v=1;2"

func registerPreviewApp(t *testing.T, hn *harness, base, upstream string) string {
	t.Helper()
	policy, _, err := preview.NewPolicy(previewsettings.PolicyOptions{
		PublicAdvertise: "http://127.0.0.1",
		Connections:     []sandboxsettings.PreviewConnection{{ConnID: "local", BaseURL: base}},
	})
	if err != nil {
		t.Fatal(err)
	}
	hn.previewPolicy = policy
	service := hn.agentPreview()
	hn.h.Preview = service
	agent := agentapi.Agent{Name: "app", AcpBackend: clicatalog.BackendCursor,
		Capabilities: &grants.AgentCapabilities{Tools: []string{grants.ToolSetPreview}}}
	if err := hn.agents.Save(agent); err != nil {
		t.Fatal(err)
	}
	sb := sandboxschema.Sandbox{Name: sandboxtest.LocalID("app"), ProjectID: "project", ProjectOwner: "admin", Status: "running"}
	chat := conversationschema.Conversation{ID: "address", ProjectID: sb.ProjectID, UserID: sb.ProjectOwner, AgentName: agent.Name,
		ChatID: "process", ToolToken: mcp.NewToken(), Status: sessionstate.Running}
	seedM4HTTPRows(t, hn, &sb)
	chat.SandboxID = sb.ID
	seedM4HTTPRows(t, hn, &chat)
	seedPreviewRuntime(t, hn, sb.Name, upstream)
	hn.host.SetActiveSession(chat.ID, agent.Capabilities)
	text, failed := mcptest.Call(t, hn.host, grants.ToolSetPreview, toolapi.Invocation{
		SessionID: chat.ID, Token: chat.ToolToken, Arguments: map[string]any{"port": 5173, "path": appEntry},
	})
	if failed {
		t.Fatal(text)
	}
	return text
}

func seedPreviewRuntime(t *testing.T, hn *harness, name, upstream string) {
	t.Helper()
	hn.fg.Seed(name)
	hn.fg.SetEndpoints(name, map[string]string{"session": "127.0.0.1:34567", "5173": upstream})
	t.Cleanup(hn.fg.Commands.Set(func(context.Context, string, int, string, io.Reader) ([]byte, error) {
		return []byte("OK pid=4242\n"), nil
	}))
}

func TestPreviewAddressRoundTrip(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.RequestURI)
	}))
	t.Cleanup(up.Close)
	for _, tc := range []struct{ name, base string }{
		{"path", ""}, {"subdomain", "http://apps.localhost:8080"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hn := newHarness(t)
			reply := registerPreviewApp(t, hn, tc.base, up.Listener.Addr().String())
			for _, endpoint := range []string{"preview", "resources"} {
				w := hn.do(http.MethodGet, "/api/conversations/address/"+endpoint, nil)
				var page struct{ Preview previewtypes.PreviewPort }
				if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || w.Code != http.StatusOK {
					t.Fatalf("%s: HTTP %d %s (%v)", endpoint, w.Code, w.Body, err)
				}
				p := page.Preview
				if p.ProxyURL != "/preview/address/5173"+appEntry || !strings.Contains(reply, p.ProxyURL) {
					t.Fatalf("proxy URL in %s: %q, tool reply %q", endpoint, p.ProxyURL, reply)
				}
				checkPreviewEntry(t, hn, p.ProxyURL)
				if tc.base == "" {
					if p.DirectURL != "" {
						t.Fatalf("path-only runner published %q", p.DirectURL)
					}
					continue
				}
				u, err := url.Parse(p.DirectURL)
				if err != nil || u.Scheme != "http" || !strings.HasSuffix(u.Host, ".apps.localhost:8080") ||
					u.RequestURI() != appEntry || !strings.Contains(reply, p.DirectURL) {
					t.Fatalf("subdomain URL in %s: %q, tool reply %q", endpoint, p.DirectURL, reply)
				}
				checkPreviewEntry(t, hn, p.DirectURL)
			}
		})
	}
}

func checkPreviewEntry(t *testing.T, hn *harness, entry string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, entry, nil)
	if w := serve(hn, req); w.Code != http.StatusOK || w.Body.String() != appEntry {
		t.Fatalf("GET %s: HTTP %d, upstream received %q, want %q", entry, w.Code, w.Body, appEntry)
	}
}

func TestSetPreviewReplacementPreservesPinnedArtifact(t *testing.T) {
	plugintest.Requires(t, "artifact")
	f := newConversationResourcesFixture(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.RequestURI)
	}))
	t.Cleanup(up.Close)
	seedPreviewRuntime(t, f.harness, sandboxtest.LocalID("current-sandbox"), up.Listener.Addr().String())
	sibling := registerSiblingPreview(t, f)
	if !f.write(t, "demo.html", "<p>demo</p>", "html") {
		t.Fatal("artifact write failed")
	}
	demo, ok, err := f.artifacts.GetRecord(t.Context(), f.session.ID, "demo.html")
	if err != nil || !ok || !f.pin(t, demo.ID, 1) {
		t.Fatalf("cannot pin demo: %v", err)
	}
	pin := attachments.FileRef{ID: demo.ID, Revision: 1}
	if !f.call(t, grants.ToolSetPreview, map[string]any{"port": 5173, "path": appEntry}) {
		t.Fatal("registering application port failed")
	}
	port, err := f.preview.ActivePreview(f.session.ID)
	if err != nil || port == nil || port.Port != 5173 {
		t.Fatalf("expected registered port: %+v, %v", port, err)
	}
	checkPreviewEntry(t, f.harness, port.ProxyURL)
	f.assertResources(t, pin, "")
	external := up.URL + "/external?version=2"
	if !f.call(t, grants.ToolSetPreview, map[string]any{"url": external, "label": "Outside"}) {
		t.Fatal("URL replacement failed")
	}
	verifyExternalPreview(t, f, external)
	if w := f.do(http.MethodGet, port.ProxyURL, nil); w.Code != http.StatusNotFound {
		t.Fatalf("replaced port still available: HTTP %d", w.Code)
	}
	for _, args := range []map[string]any{{"port": 22}, {"url": "/bad"}, {"port": 5173, "path": "//bad.test"}} {
		if f.call(t, grants.ToolSetPreview, args) {
			t.Fatalf("invalid replacement accepted: %v", args)
		}
	}
	f.assertResources(t, pin, external)
	if got, err := f.preview.ActivePreview(sibling.SessionID); err != nil || got == nil || *got != sibling {
		t.Fatalf("sibling registration changed: %+v, %v", got, err)
	}
}

func registerSiblingPreview(t *testing.T, f *conversationResourcesFixture) previewtypes.PreviewPort {
	t.Helper()
	other := f.session
	other.ID, other.ChatID, other.ToolToken = "sibling", "other-worker", mcp.NewToken()
	seedM4HTTPRows(t, f.harness, &other)
	f.host.SetActiveSession(other.ID, &grants.AgentCapabilities{Tools: []string{grants.ToolSetPreview}})
	call := toolapi.Invocation{SessionID: other.ID, Token: other.ToolToken, Arguments: map[string]any{"url": "https://sibling.example.test/"}}
	if text, failed := mcptest.Call(t, f.host, grants.ToolSetPreview, call); failed {
		t.Fatal(text)
	}
	got, err := f.preview.ActivePreview(other.ID)
	if err != nil || got == nil || got.URL != "https://sibling.example.test/" {
		t.Fatalf("missing sibling URL: %+v, %v", got, err)
	}
	return *got
}

func verifyExternalPreview(t *testing.T, f *conversationResourcesFixture, want string) {
	t.Helper()
	w := f.do(http.MethodGet, "/api/conversations/"+f.session.ID+"/preview", nil)
	var data struct{ Preview previewtypes.PreviewPort }
	if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil || w.Code != http.StatusOK {
		t.Fatalf("get preview: HTTP %d %s", w.Code, w.Body)
	}
	p := data.Preview
	if p.URL != want || p.Port != 0 || p.ProxyURL != "" || p.DirectURL != "" || p.Label != "Outside" {
		t.Fatalf("URL did not replace port: %+v", p)
	}
	resp, err := http.Get(p.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK || string(body) != "/external?version=2" {
		t.Fatalf("open external app: HTTP %d %q %v", resp.StatusCode, body, err)
	}
}
