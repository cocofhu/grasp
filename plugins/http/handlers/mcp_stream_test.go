package handlers_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/mcp/host/mcptest"
)

type mcpHTTPClient struct {
	t     *testing.T
	ctx   context.Context
	http  *http.Client
	url   string
	token string
	sid   string
}

func newMCPHTTPClient(t *testing.T, srv *httptest.Server, sessionID, token string) *mcpHTTPClient {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	c := &mcpHTTPClient{t: t, ctx: ctx, http: srv.Client(), url: srv.URL + "/mcp/sessions/" + sessionID, token: token}
	resp := c.request(http.MethodPost, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`, "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("initialize: %d", resp.StatusCode)
	}
	c.sid = resp.Header.Get("Mcp-Session-Id")
	if c.sid == "" {
		t.Fatal("initialize did not assign an MCP session")
	}
	var out struct {
		Result struct {
			Capabilities struct {
				Tools struct{ ListChanged bool } `json:"tools"`
			} `json:"capabilities"`
		} `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || !out.Result.Capabilities.Tools.ListChanged {
		t.Fatalf("initialize must advertise listChanged, err=%v result=%+v", err, out)
	}
	return c
}

func (c *mcpHTTPClient) request(method, body, accept string) *http.Response {
	c.t.Helper()
	req, err := http.NewRequestWithContext(c.ctx, method, c.url, strings.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if c.sid != "" {
		req.Header.Set("Mcp-Session-Id", c.sid)
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	return resp
}

func (c *mcpHTTPClient) rpc(body string) map[string]any {
	c.t.Helper()
	resp := c.request(http.MethodPost, body, "application/json, text/event-stream")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		c.t.Fatalf("RPC status=%d", resp.StatusCode)
	}
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		c.t.Fatal(err)
	}
	if out["error"] != nil {
		c.t.Fatalf("RPC error: %v", out)
	}
	return out["result"].(map[string]any)
}

func (c *mcpHTTPClient) tools() map[string]bool {
	c.t.Helper()
	names := map[string]bool{}
	for _, tool := range c.rpc(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)["tools"].([]any) {
		names[tool.(map[string]any)["name"].(string)] = true
	}
	return names
}

func (c *mcpHTTPClient) listen() (*http.Response, *bufio.Scanner) {
	c.t.Helper()
	resp := c.request(http.MethodGet, "", "text/event-stream")
	c.t.Cleanup(func() { _ = resp.Body.Close() })
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" {
		c.t.Fatalf("SSE status=%d headers=%v", resp.StatusCode, resp.Header)
	}
	if resp.Header.Get("X-Accel-Buffering") != "no" {
		c.t.Fatal("SSE must disable proxy buffering")
	}
	return resp, bufio.NewScanner(resp.Body)
}

func expectToolsChanged(t *testing.T, scan *bufio.Scanner) {
	t.Helper()
	event, data := "", ""
	for scan.Scan() {
		line := scan.Text()
		if strings.HasPrefix(line, "event: ") {
			event = strings.TrimPrefix(line, "event: ")
		} else if strings.HasPrefix(line, "data: ") {
			data = strings.TrimPrefix(line, "data: ")
		} else if line == "" && data != "" {
			var notification map[string]any
			if err := json.Unmarshal([]byte(data), &notification); err != nil {
				t.Fatal(err)
			}
			if event != "message" || notification["jsonrpc"] != "2.0" || notification["method"] != "notifications/tools/list_changed" || notification["id"] != nil {
				t.Fatalf("unexpected SSE notification: event=%q data=%s", event, data)
			}
			return
		}
	}
	t.Fatalf("SSE ended before notification: %v", scan.Err())
}

func TestMCPStreamRefreshesCachedUngrantedTools(t *testing.T) {
	accepted := make(chan string, 2)
	var tools mcp.ToolInputs
	tools.Conversation.StoreInteraction = func(_ context.Context, id, _ string, questions []message.ReactQuestion, forms []message.ReactForm) error {
		if id == "chat-stream" && len(questions) == 1 && len(forms) == 0 {
			accepted <- questions[0].Prompt
		}
		return nil
	}
	h := newHarnessWithTools(t, plugintest.NodeInputs{}, tools)
	token := mcptest.Grant(h.host, "chat-stream")
	h.host.SetActiveSession("chat-stream", nil)
	srv := httptest.NewServer(h.r)
	defer srv.Close()
	c := newMCPHTTPClient(t, srv, "chat-stream", token)
	cached := c.tools()
	if cached["ask_question"] {
		t.Fatal("Ungranted must hide ask_question")
	}
	_, scan := c.listen()
	h.host.SetActiveSession("chat-stream", testClarifyCaps)
	expectToolsChanged(t, scan)
	// The simulated client only refreshes its cache in response to the SSE
	// notification, then permits the tool call through that refreshed cache.
	cached = c.tools()
	if !cached["ask_question"] {
		t.Fatal("notification did not lead to Granted tool discovery")
	}
	call := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"ask_question","arguments":{"questions":[{"prompt":"Continue?"}]}}}`
	if out := c.rpc(call); out["isError"] == true {
		t.Fatalf("Granted tool call failed: %v", out)
	}
	h.host.SetActiveSession("chat-stream", nil)
	expectToolsChanged(t, scan)
	if c.tools()["ask_question"] || c.rpc(call)["isError"] != true {
		t.Fatal("revoking Granted must hide and reject ask_question")
	}
	if len(accepted) != 1 || <-accepted != "Continue?" {
		t.Fatal("only the granted call should reach the conversation")
	}
	mcptest.End(h.host, "chat-stream")
	if scan.Scan() {
		t.Fatalf("ending the scope must close the stream, got %q", scan.Text())
	}
}

func TestMCPStreamSessionsReconnectAndDelete(t *testing.T) {
	h := newHarness(t)
	token := mcptest.Grant(h.host, "chat-stream")
	srv := httptest.NewServer(h.r)
	defer srv.Close()
	a := newMCPHTTPClient(t, srv, "chat-stream", token)
	b := newMCPHTTPClient(t, srv, "chat-stream", token)
	if a.sid == b.sid {
		t.Fatal("different clients need distinct sessions")
	}
	_, old := a.listen()
	_, current := a.listen()
	if old.Scan() {
		t.Fatal("reconnecting a session must close its previous stream")
	}
	_, other := b.listen()

	h.host.SetActiveSession("chat-stream", testClarifyCaps)
	expectToolsChanged(t, current)
	expectToolsChanged(t, other)
	resp := a.request(http.MethodDelete, "", "")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || current.Scan() {
		t.Fatal("DELETE must close only its own session's stream")
	}
	// The session ID is not a credential: a client reusing a deleted ID with
	// a valid token gets a fresh session instead of a dead MCP connection.
	resp = a.request(http.MethodPost, `{"jsonrpc":"2.0","id":4,"method":"ping"}`, "")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reused session ID should be re-adopted, got %d", resp.StatusCode)
	}
	h.host.SetActiveSession("chat-stream", nil)
	expectToolsChanged(t, other)
	// Disconnect B, change the surface offline, and reconnect. The new GET
	// must invalidate even though no stream existed when the change occurred.
	resp = b.request(http.MethodGet, "", "text/event-stream")
	_ = resp.Body.Close()
	h.host.SetActiveSession("chat-stream", testClarifyCaps)
	_, reconnected := b.listen()
	expectToolsChanged(t, reconnected)
	mcptest.End(h.host, "chat-stream")
	if reconnected.Scan() {
		t.Fatal("ending the scope must close the reconnected stream")
	}
}

func TestMCPStreamSessionIsolationAndAuthorization(t *testing.T) {
	h := newHarness(t)
	tokenA := mcptest.Grant(h.host, "chat-a")
	tokenB := mcptest.Grant(h.host, "chat-b")
	srv := httptest.NewServer(h.r)
	defer srv.Close()
	a := newMCPHTTPClient(t, srv, "chat-a", tokenA)
	b := newMCPHTTPClient(t, srv, "chat-b", tokenB)
	b.sid = a.sid
	resp := b.request(http.MethodGet, "", "text/event-stream")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-session session must be 404, got %d", resp.StatusCode)
	}
	a.token = tokenB
	resp = a.request(http.MethodGet, "", "text/event-stream")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong token must be 401, got %d", resp.StatusCode)
	}
	a.token = tokenA
	resp = a.request(http.MethodGet, "", "application/json")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotAcceptable {
		t.Fatalf("GET without SSE Accept must be 406, got %d", resp.StatusCode)
	}
	h.host.SetActiveSession("chat-a", testClarifyCaps)
	_, stream := a.listen()
	expectToolsChanged(t, stream) // catches a change made before the first GET
	mcptest.End(h.host, "chat-a")
	if stream.Scan() {
		t.Fatal("ending the scope must close the stream")
	}
}
