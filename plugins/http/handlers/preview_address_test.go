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

	"github.com/cocofhu/grasp/plugins/agent-loop/preview"
	previewsettings "github.com/cocofhu/grasp/plugins/agent-loop/preview/settings"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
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
	hn.host.SetPreviewSandboxOps(service)
	hn.host.SetPreviewStore(service)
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
	hn.fg.Seed(sb.Name)
	hn.fg.SetEndpoints(sb.Name, map[string]string{"session": "127.0.0.1:34567", "5173": upstream})
	t.Cleanup(hn.fg.Commands.Set(func(context.Context, string, int, string, io.Reader) ([]byte, error) {
		return []byte("OK pid=4242\n"), nil
	}))
	hn.host.SetActiveSession(chat.ID, agent.Capabilities)
	text, failed := hn.host.ToolSetPreview(t.Context(), toolapi.Invocation{
		SessionID: chat.ID, Token: chat.ToolToken, Arguments: map[string]any{"port": 5173, "path": appEntry},
	})
	if failed {
		t.Fatal(text)
	}
	return text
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
				var page struct{ Preview mcp.PreviewPort }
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
