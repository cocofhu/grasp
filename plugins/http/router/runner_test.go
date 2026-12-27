package router

import (
	"context"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/http/handlers"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
)

func TestRunnerRouteSelection(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &handlers.Handlers{}
	r := RouteInputs{}.Runner(h)
	public := RouteInputs{}.Router(h, nil)
	want := []string{"POST " + sessionMCP}
	if plugintest.Selected("reference/artifact") {
		want = append(want, "GET "+sessionMCP+"/references/:refId")
	}
	var got []string
	for _, route := range r.Routes() {
		got = append(got, route.Method+" "+route.Path)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("Runner routes %q, want %q", got, want)
	}
	for _, path := range []string{
		"/", "/api/live", "/api/health", "/api/auth/login", "/api/installation/maintenance", "/api/conversations",
		"/api/conversations/a/chat", "/api/conversations/a/turns", "/api/conversations/a/queue", "/api/conversations/a/interactions",
		"/api/v1/sandboxes", "/api/sandboxes", "/api/turn/start", "/api/turn/observe", "/runner",
		"/api/artifacts", "/api/blobs/data", "/_internal/doctor/artifact-sessions", "/_internal/doctor/sandboxes",
		"/sandbox/a/ide", "/preview/a/8080/", "/embed-api/conversations/a/chat", "/mcp/sessions/a/embed-origin",
		"/mcp/sessions/a/", "/mcp/sessions/a/references", "/runtime", "/bootstrap", "/ws",
	} {
		for _, method := range []string{"GET", "POST", "OPTIONS", "DELETE", "HEAD"} {
			w := httptest.NewRecorder()
			req := httptest.NewRequest(method, path, nil)
			req.Header.Set("Authorization", "Bearer example")
			req.Header.Set("Upgrade", "websocket")
			req.Host = "preview.example.org"
			r.ServeHTTP(w, req)
			if w.Code != 404 || w.Header().Get("Access-Control-Allow-Origin") != "" || w.Header().Get("Location") != "" {
				t.Errorf("unexpected route %s %s: %d", method, path, w.Code)
			}
		}
	}
	w := httptest.NewRecorder()
	public.ServeHTTP(w, httptest.NewRequest("GET", "/api/live", nil))
	if w.Code != 200 {
		t.Fatalf("public liveness: %d", w.Code)
	}
}

func TestRunnerRequiresTurn(t *testing.T) {
	gin.SetMode(gin.TestMode)
	host := mcp.NewTransport()
	t.Cleanup(host.Stop)
	tools := host.ToolInputs()
	const id = "current"
	calls := 0
	tools.Conversation.GetHistory = func(_ context.Context, call toolapi.Invocation) (string, bool) {
		calls++
		if call.SessionID != id || call.Token != "only-current" {
			t.Error("wrong session or credential")
		}
		return "current history", false
	}
	if err := host.InstallTools(tools); err != nil {
		t.Fatal(err)
	}
	host.AddScopeSource(func(s string) (string, bool, bool) { return "local", true, s == "diagnostic" })
	caps := &grants.AgentCapabilities{Tools: []string{"get_history", grants.ToolAskForm, grants.ToolAskQuestion, "read_artifact"}}
	if err := host.BindPlatform(func(ctx context.Context, s, token string) (context.Context, *grants.AgentCapabilities, error) {
		if s != id || token != "only-current" {
			return ctx, nil, mcp.ErrUnauthorized
		}
		return ctx, caps, nil
	}); err != nil {
		t.Fatal(err)
	}
	engine := RouteInputs{}.Runner(&handlers.Handlers{MCP: host})
	const path = "/mcp/sessions/current"
	const call = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_history","arguments":{}}}`
	request := func(uri, body string, status int, headers ...string) string {
		t.Helper()
		r := httptest.NewRequest("POST", uri, strings.NewReader(body))
		for _, v := range headers {
			r.Header.Add("Authorization", v)
		}
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, r)
		if w.Code != status || strings.Contains(w.Body.String(), "only-current") {
			t.Fatalf("%s returned %d, want %d or reflected a bearer", uri, w.Code, status)
		}
		return w.Body.String()
	}
	const auth = "Bearer only-current"
	request(path, call, 401)
	request(path, call, 401, "only-current")
	request(path, call, 401, auth, auth)
	request("/mcp/sessions/sibling", call, 401, auth)
	request("/mcp/sessions/diagnostic", call, 401, "Bearer local")
	request(path+"?sessionId=sibling", call, 400, auth)
	request("/mcp/sessions/current%2Fsibling", call, 404, auth)
	request(path, `{"jsonrpc":"2.0","id":1,"method":"initialize"}`, 400, auth)
	list := request(path, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, 200, auth)
	if !strings.Contains(list, "get_history") || strings.Contains(list, "ask_question") || strings.Contains(list, "ask_form") ||
		strings.Contains(list, "read_artifact") != plugintest.Selected("artifact") {
		t.Fatal("incorrect Runner discovery")
	}
	for _, tool := range []string{grants.ToolAskQuestion, grants.ToolAskForm} {
		if !strings.Contains(request(path, strings.Replace(call, "get_history", tool, 1), 200, auth), `"isError":true`) {
			t.Fatalf("interaction %s reached provider", tool)
		}
	}
	if !strings.Contains(request(path, call, 200, auth), "current history") || calls != 1 {
		t.Fatal("incorrect tool dispatch")
	}
	if !caps.HasTool(grants.ToolAskQuestion) {
		t.Fatal("Runner restrictions changed public grants")
	}
}
