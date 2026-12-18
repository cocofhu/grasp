package mcp

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
)

// TestCallToolErrorBranches exercises the guard/error branches of callTool that
// the happy-path tests don't reach: auth, node-type gating, empty/invalid args,
// and the update_plan_status state machine.
func TestCallToolErrorBranches(t *testing.T) {
	store := &memStore{}
	h := NewHost(store)
	runID := "r"
	tok := grantScope(h, runID)

	assertErr := func(body string) {
		t.Helper()
		if _, isErr := toolText(t, call(t, h, runID, tok, body)); !isErr {
			t.Fatalf("expected error result for %s", body)
		}
	}
	tc := func(id int, name, argsJSON string) string {
		return `{"jsonrpc":"2.0","id":` + itoa(id) + `,"method":"tools/call","params":{"name":"` + name + `","arguments":` + argsJSON + `}}`
	}

	// write_artifact without a name.
	assertErr(tc(1, "write_artifact", `{"content":"x"}`))
	// unknown tool.
	assertErr(tc(2, "does_not_exist", `{}`))

	// ask_question with a wrong token (tool-level authorize fails).
	if _, isErr := toolText(t, call(t, h, runID, "wrong-token", tc(3, "ask_question", `{"questions":[{"prompt":"q"}]}`))); !isErr {
		t.Fatal("ask_question with bad token should error")
	}
	// ask_question on a non-react node.
	h.SetActiveNode(runID, "n", capsPlain, "")
	assertErr(tc(4, "ask_question", `{"questions":[{"prompt":"q"}]}`))
	// ask_question on a react node but with empty questions.
	h.SetActiveNode(runID, "n", capsClarify, "")
	assertErr(tc(5, "ask_question", `{"questions":[]}`))

	// parseQuestions accepts bare-string and object options, fills ids, and
	// skips prompt-less entries.
	qs := parseQuestions([]any{
		map[string]any{"text": "问题一", "options": []any{"A", map[string]any{"id": "b", "label": "B"}}},
		map[string]any{"id": "x", "prompt": "问题二", "allowMultiple": true},
		map[string]any{"foo": "bar"}, // no prompt -> skipped
		"not-an-object",              // skipped
	})
	if len(qs) != 2 || qs[0].ID != "q1" || qs[1].ID != "x" || !qs[1].AllowMultiple {
		t.Fatalf("parseQuestions = %+v", qs)
	}
	if parseQuestions("not-a-list") != nil {
		t.Error("parseQuestions non-list -> nil")
	}

	// Single-select: at most one recommended kept (first wins).
	rq := parseQuestions([]any{
		map[string]any{"prompt": "选一个", "options": []any{
			map[string]any{"label": "A"},
			map[string]any{"label": "B", "recommended": true},
			map[string]any{"label": "C", "recommended": true},
		}},
	})
	if len(rq) != 1 || len(rq[0].Options) != 3 {
		t.Fatalf("recommended parse shape = %+v", rq)
	}
	if rq[0].Options[0].Recommended || !rq[0].Options[1].Recommended || rq[0].Options[2].Recommended {
		t.Fatalf("expected only the first recommended kept for single-select, got %+v", rq[0].Options)
	}

	// Multi-select: keep every recommended mark.
	mq := parseQuestions([]any{
		map[string]any{"prompt": "多选", "allowMultiple": true, "options": []any{
			map[string]any{"label": "A", "recommended": true},
			map[string]any{"label": "B"},
			map[string]any{"label": "C", "recommended": true},
		}},
	})
	if len(mq) != 1 || len(mq[0].Options) != 3 || !mq[0].AllowMultiple {
		t.Fatalf("multi recommended parse shape = %+v", mq)
	}
	if !mq[0].Options[0].Recommended || mq[0].Options[1].Recommended || !mq[0].Options[2].Recommended {
		t.Fatalf("expected all recommended kept for multi-select, got %+v", mq[0].Options)
	}

	// demoHtml is parsed and preserved; empty values are ignored.
	dh := parseQuestions([]any{
		map[string]any{"prompt": "UI?", "options": []any{
			map[string]any{"label": "A", "demoHtml": "<!doctype html><html></html>", "recommended": true},
			map[string]any{"label": "B", "demoHtml": ""},
			"纯文字",
		}},
	})
	if len(dh) != 1 || len(dh[0].Options) != 3 {
		t.Fatalf("demoHtml parse shape = %+v", dh)
	}
	if dh[0].Options[0].DemoHtml != "<!doctype html><html></html>" || !dh[0].Options[0].Recommended {
		t.Fatalf("demoHtml + recommended = %+v", dh[0].Options[0])
	}
	if dh[0].Options[1].DemoHtml != "" || dh[0].Options[2].DemoHtml != "" {
		t.Fatalf("empty demoHtml should be ignored, got %+v", dh[0].Options[1:])
	}

	// ServeRPC transport branches: parse error, unknown method, notification.
	if status, _ := h.ServeRPC(runID, tok, []byte(`not json`)); status != 400 {
		t.Errorf("parse error status = %d", status)
	}
	if _, resp := h.ServeRPC(runID, tok, []byte(`{"jsonrpc":"2.0","id":1,"method":"no_such_method"}`)); !strings.Contains(string(resp), "method not found") {
		t.Error("unknown method should report method not found")
	}
	if status, _ := h.ServeRPC(runID, tok, []byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)); status != 202 {
		t.Errorf("notification status = %d", status)
	}
}

func itoa(i int) string {
	return strconv.Itoa(i)
}

// hanOutsideFixture reports Han characters in md that the fixture json did
// not supply.
func hanOutsideFixture(md, fixture string) bool {
	for _, r := range md {
		if unicode.Is(unicode.Han, r) && !strings.ContainsRune(fixture, r) {
			return true
		}
	}
	return false
}

// TestScopeSourceDecidesAuthorization: authorization is read from the owning
// ScopeSource on every call, so a token follows its owner's state without
// anyone registering or revoking it.
func TestScopeSourceDecidesAuthorization(t *testing.T) {
	h := NewHost(&memStore{})
	if h.AuthorizeRun("run", "tok") {
		t.Fatal("without a scope source no token may authorize")
	}
	live := true
	h.AddScopeSource(func(runID string) (string, bool, bool) {
		if runID != "run" {
			return "", false, false
		}
		return "tok", live, true
	})
	// A later source never overrides the owner that claimed the namespace.
	h.AddScopeSource(func(string) (string, bool, bool) { return "other", true, true })

	for _, tc := range []struct {
		runID, token, want string
	}{
		{"run", "tok", ""},
		{"run", "wrong", tokenMismatch},
		{"run", "", tokenMismatch},
		{"unowned", "other", ""},
	} {
		if got := h.checkScope(tc.runID, tc.token); got != tc.want {
			t.Errorf("checkScope(%q, %q) = %q, want %q", tc.runID, tc.token, got, tc.want)
		}
	}
	live = false
	if got := h.checkScope("run", "tok"); got != scopeEnded {
		t.Errorf("ended owner: %q, want %q", got, scopeEnded)
	}
	live = true
	if got := NewHost(&memStore{}).checkScope("run", "tok"); got != scopeUnknown {
		t.Errorf("no owner: %q, want %q", got, scopeUnknown)
	}
}

// TestReleaseRunRefusedWhileScopeLive: releasing a namespace whose owner is
// still live must not drop the executing node's state.
func TestReleaseRunRefusedWhileScopeLive(t *testing.T) {
	h := NewHost(&memStore{})
	live := true
	h.AddScopeSource(func(runID string) (string, bool, bool) { return "tok", live, runID == "run" })
	h.SetActiveNode("run", "impl", capsPreview, "")
	sid := h.newToolSession("run")

	h.ReleaseRun("run", "test")
	if h.ActiveNode("run") != "impl" || !h.hasToolSession("run", sid) {
		t.Fatal("release of a live scope dropped its state")
	}
	live = false
	h.ReleaseRun("run", "test")
	if h.ActiveNode("run") != "mcp" || h.hasToolSession("run", sid) {
		t.Fatal("release of an ended scope must drop its state")
	}
}

// TestActiveNodeSourceFallback covers the capability gate fallback: when the
// in-memory SetActiveNode registration is gone (server restart / a replica that
// never executed the node), ActiveNode/ActiveCaps resolve from the persisted
// source so node-scoped tools (e.g. set_preview) re-gate correctly.
func TestActiveNodeSourceFallback(t *testing.T) {
	h := NewHost(&memStore{})

	if got := h.ActiveCaps("run"); got != nil {
		t.Fatalf("ActiveCaps without state = %+v, want nil", got)
	}
	if got := h.ActiveNode("run"); got != "mcp" {
		t.Fatalf("ActiveNode without state = %q, want \"mcp\"", got)
	}

	calls := 0
	h.SetActiveNodeSource(func(runID string) (string, *models.AgentCapabilities, lang.Tag, bool) {
		if runID != "run" {
			return "", nil, "", false
		}
		calls++
		return "preview_auz1", capsPreview, lang.EN, true
	})

	if got := h.ActiveCaps("run"); !got.CanPreview() {
		t.Fatalf("ActiveCaps via fallback = %+v, want preview caps", got)
	}
	if got := h.ActiveNode("run"); got != "preview_auz1" {
		t.Fatalf("ActiveNode via fallback = %q, want preview_auz1", got)
	}
	if got := h.ActiveLanguage("run"); got != lang.EN {
		t.Fatalf("ActiveLanguage via fallback = %q, want %q", got, lang.EN)
	}
	if calls != 3 {
		t.Fatalf("expected fresh grants on each lookup, got %d", calls)
	}
	h.SetActiveNode("run", "stale", capsClarify, "")
	if h.ActiveCaps("run").HasTool("ask_question") {
		t.Fatal("local grants overrode authoritative source")
	}
	if got := h.ActiveCaps("other"); got != nil {
		t.Fatalf("ActiveCaps for unknown run = %+v, want nil", got)
	}
}

func TestServeRPCEdges(t *testing.T) {
	h := NewHost(&memStore{})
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
	// write_artifact missing name.
	if _, isErr := toolText(t, call(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"write_artifact","arguments":{"content":"x"}}}`)); !isErr {
		t.Error("write_artifact without name should error")
	}
}

// callRaw is like the existing call helper but does not fail on a JSON-RPC
// error response (so error branches can be asserted).
func callRaw(t *testing.T, h *Host, runID, token, body string) map[string]any {
	t.Helper()
	_, resp := h.ServeRPC(runID, token, []byte(body))
	var out map[string]any
	if err := json.Unmarshal(resp, &out); err != nil {
		t.Fatalf("bad json: %v (%s)", err, resp)
	}
	return out
}
