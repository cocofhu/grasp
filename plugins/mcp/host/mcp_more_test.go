package mcp

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
)

// TestCallToolErrorBranches exercises the guard/error branches of callTool that
// the happy-path tests don't reach: auth, session tool grants and invalid arguments.
func TestCallToolErrorBranches(t *testing.T) {
	store := &memStore{}
	h := newToolHost(store)
	sessionID := "r"
	tok := grantScope(h, sessionID)

	assertErr := func(body string) {
		t.Helper()
		if _, isErr := toolText(t, call(t, h, sessionID, tok, body)); !isErr {
			t.Fatalf("expected error result for %s", body)
		}
	}
	tc := func(id int, name, argsJSON string) string {
		return `{"jsonrpc":"2.0","id":` + itoa(id) + `,"method":"tools/call","params":{"name":"` + name + `","arguments":` + argsJSON + `}}`
	}

	// register_artifact without a name.
	assertErr(tc(1, "register_artifact", `{"content":"x"}`))
	// unknown tool.
	assertErr(tc(2, "does_not_exist", `{}`))

	// ask_question with a wrong token (tool-level authorize fails).
	if _, isErr := toolText(t, call(t, h, sessionID, "wrong-token", tc(3, "ask_question", `{"questions":[{"prompt":"q"}]}`))); !isErr {
		t.Fatal("ask_question with bad token should error")
	}
	// ask_question without a grant.
	h.SetActiveSession(sessionID, capsPlain)
	assertErr(tc(4, "ask_question", `{"questions":[{"prompt":"q"}]}`))
	// ask_question with a grant but empty questions.
	h.SetActiveSession(sessionID, capsClarify)
	assertErr(tc(5, "ask_question", `{"questions":[]}`))

	// ServeRPC transport branches: parse error, unknown method, notification.
	if status, _ := h.ServeRPC(sessionID, tok, []byte(`not json`)); status != 400 {
		t.Errorf("parse error status = %d", status)
	}
	if _, resp := h.ServeRPC(sessionID, tok, []byte(`{"jsonrpc":"2.0","id":1,"method":"no_such_method"}`)); !strings.Contains(string(resp), "method not found") {
		t.Error("unknown method should report method not found")
	}
	if status, _ := h.ServeRPC(sessionID, tok, []byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)); status != 202 {
		t.Errorf("notification status = %d", status)
	}
}

func itoa(i int) string {
	return strconv.Itoa(i)
}

// TestScopeSourceDecidesAuthorization: authorization is read from the owning
// ScopeSource on every call, so a token follows its owner's state without
// anyone registering or revoking it.
func TestScopeSourceDecidesAuthorization(t *testing.T) {
	h := newToolHost(&memStore{})
	if h.AuthorizeSession("chat", "tok") {
		t.Fatal("without a scope source no token may authorize")
	}
	live := true
	h.AddScopeSource(func(sessionID string) (string, bool, bool) {
		if sessionID != "chat" {
			return "", false, false
		}
		return "tok", live, true
	})
	// A later source never overrides the owner that claimed the namespace.
	h.AddScopeSource(func(string) (string, bool, bool) { return "other", true, true })

	for _, tc := range []struct {
		sessionID, token, want string
	}{
		{"chat", "tok", ""},
		{"chat", "wrong", tokenMismatch},
		{"chat", "", tokenMismatch},
		{"unowned", "other", ""},
	} {
		if got := h.checkScope(tc.sessionID, tc.token); got != tc.want {
			t.Errorf("checkScope(%q, %q) = %q, want %q", tc.sessionID, tc.token, got, tc.want)
		}
	}
	live = false
	if got := h.checkScope("chat", "tok"); got != scopeEnded {
		t.Errorf("ended owner: %q, want %q", got, scopeEnded)
	}
	live = true
	if got := newToolHost(&memStore{}).checkScope("chat", "tok"); got != scopeUnknown {
		t.Errorf("no owner: %q, want %q", got, scopeUnknown)
	}
}

// TestReleaseSessionRefusedWhileScopeLive: releasing a namespace whose owner is
// still live must not drop the active session's state.
func TestReleaseSessionRefusedWhileScopeLive(t *testing.T) {
	h := newToolHost(&memStore{})
	live := true
	h.AddScopeSource(func(sessionID string) (string, bool, bool) { return "tok", live, sessionID == "chat" })
	h.SetActiveSession("chat", capsPreview)
	sid := h.newToolSession("chat")

	h.ReleaseSession("chat", "test")
	if h.ActiveCaps("chat") != capsPreview || !h.hasToolSession("chat", sid) {
		t.Fatal("release of a live scope dropped its state")
	}
	live = false
	h.ReleaseSession("chat", "test")
	if h.ActiveCaps("chat") != nil || h.hasToolSession("chat", sid) {
		t.Fatal("release of an ended scope must drop its state")
	}
}

// Stored grants apply after restart and override stale in-memory grants.
func TestAuthoritativeSessionSource(t *testing.T) {
	h := newToolHost(&memStore{})

	if got := h.ActiveCaps("chat"); got != nil {
		t.Fatalf("ActiveCaps without state = %+v, want nil", got)
	}

	calls := 0
	if err := h.SetSessionSource(func(sessionID string) (*grantsapi.AgentCapabilities, bool) {
		if sessionID != "chat" {
			return nil, false
		}
		calls++
		return capsPreview, true
	}); err != nil {
		t.Fatal(err)
	}

	if got := h.ActiveCaps("chat"); !got.CanPreview() {
		t.Fatalf("ActiveCaps via source = %+v, want preview caps", got)
	}
	if calls != 1 {
		t.Fatalf("expected fresh grants on each lookup, got %d", calls)
	}
	h.SetActiveSession("chat", capsClarify)
	if h.ActiveCaps("chat").HasTool("ask_question") {
		t.Fatal("local grants overrode authoritative source")
	}
	if got := h.ActiveCaps("other"); got != nil {
		t.Fatalf("ActiveCaps for unknown session = %+v, want nil", got)
	}
}

func TestServeRPCEdges(t *testing.T) {
	h := newToolHost(&memStore{})
	tok := grantScope(h, "r")

	// Parse error -> 400.
	if status, _ := h.ServeRPC("r", tok, []byte(`{not json`)); status != 400 {
		t.Errorf("parse error status = %d, want 400", status)
	}
	// ping.
	if status, _ := h.ServeRPC("r", tok, []byte(`{"jsonrpc":"2.0","id":1,"method":"ping"}`)); status != 200 {
		t.Error("ping should be 200")
	}
	// Unknown method with id -> JSON-RPC error.
	call := func(body string) map[string]any { return callRaw(t, h, "r", tok, body) }
	resp := call(`{"jsonrpc":"2.0","id":2,"method":"bogus"}`)
	if resp["error"] == nil {
		t.Error("unknown method should return a JSON-RPC error")
	}
	// Unknown notification (no id) -> 202.
	if status, body := h.ServeRPC("r", tok, []byte(`{"jsonrpc":"2.0","method":"bogus/notify"}`)); status != 202 || body != nil {
		t.Errorf("unknown notification = %d/%s", status, body)
	}
	// initialize echoes the client protocol version.
	init := call(`{"jsonrpc":"2.0","id":3,"method":"initialize","params":{"protocolVersion":"2025-01-01"}}`)
	if init["result"].(map[string]any)["protocolVersion"] != "2025-01-01" {
		t.Error("initialize should echo the client protocolVersion")
	}
	// unknown tool name.
	if _, isErr := toolText(t, call(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"nope","arguments":{}}}`)); !isErr {
		t.Error("unknown tool should be an error result")
	}
	// register_artifact missing name.
	if _, isErr := toolText(t, call(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"register_artifact","arguments":{"content":"x"}}}`)); !isErr {
		t.Error("register_artifact without name should error")
	}
}

// callRaw is like the existing call helper but does not fail on a JSON-RPC
// error response (so error branches can be asserted).
func callRaw(t *testing.T, h *Host, sessionID, token, body string) map[string]any {
	t.Helper()
	_, resp := h.ServeRPC(sessionID, token, []byte(body))
	var out map[string]any
	if err := json.Unmarshal(resp, &out); err != nil {
		t.Fatalf("bad json: %v (%s)", err, resp)
	}
	return out
}

func TestAuditOmitsArgumentsOfUnregisteredTools(t *testing.T) {
	h := newToolHost(&memStore{})
	token := grantScope(h, "chat")
	for _, name := range []string{"unknown_tool", "page_retired"} {
		t.Run(name, func(t *testing.T) {
			audited := false
			h.SetAuditHook(func(_ string, tool string, args map[string]any, _ string, failed bool) {
				audited = true
				if tool != name || !failed || args != nil {
					t.Fatal("rejected tool must be audited without arguments")
				}
			})
			req := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + name + `","arguments":{"message":"private"}}}`
			if _, failed := toolText(t, call(t, h, "chat", token, req)); !failed || !audited {
				t.Fatal("missing failure or audit record")
			}
		})
	}
}
