package codex

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"backend/internal/acp"
	"backend/internal/provider"
)

func TestPlatformDiscoveryAndResume(t *testing.T) {
	const managed = `{"command":"grasp-runner","args":["mcp","--stdio"],"enabled":true}`
	t.Setenv("GRASP_FAKE_CODEX_UA", "grasp/0.177.4 (Linux)")
	t.Setenv("GRASP_FAKE_CODEX_MCP", managed)
	opts := provider.OpenOptions{StateDir: t.TempDir(), PlatformTools: []provider.PlatformTool{{Name: "get_history", InputSchema: json.RawMessage(`{"type":"object"}`)}}}
	check := func(want bool) string {
		t.Helper()
		s, _ := open(t, opts)
		if s.Capabilities().TurnScopedTools != want {
			t.Fatalf("turn-scoped tools = %v, want %v", !want, want)
		}
		_ = s.Close()
		return s.SessionID()
	}
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	if err := os.Mkdir(filepath.Join(home, "sessions"), 0700); err != nil {
		t.Fatal(err)
	}
	id := check(true)
	for thread, tools := range map[string]string{"legacy": "null", id: `[{"name":"grasp-tool_get_history"}]`} {
		meta := fmt.Sprintf(`{"type":"session_meta","payload":{"id":%q,"history_mode":"paginated","dynamic_tools":%s}}`, thread, tools)
		if err := os.WriteFile(filepath.Join(home, "sessions", thread+".jsonl"), []byte(meta+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	opts.ResumeSessionID = "legacy"
	check(false)
	opts.ResumeSessionID = id
	check(true)
	opts.PlatformTools[0].Name = "set_preview"
	forked := check(true)
	if forked == id {
		t.Fatal("resumed a stale dynamic catalog")
	}
	opts.ResumeSessionID = forked
	if check(true) != forked {
		t.Fatal("did not reuse refreshed catalog")
	}
	opts.ResumeSessionID = id
	opts.PlatformTools = nil
	if check(false) == id {
		t.Fatal("retained tools after revoking all grants")
	}
	opts.PlatformTools = []provider.PlatformTool{{Name: "set_preview", InputSchema: json.RawMessage(`{"type":"object"}`)}}
	opts.ResumeSessionID = ""
	t.Setenv("GRASP_FAKE_CODEX_MCP", strings.Replace(managed, `"enabled":true`, `"enabled":true,"disabled_tools":["set_preview"]`, 1))
	check(false)
	t.Setenv("GRASP_FAKE_CODEX_MCP", managed)
	t.Setenv("GRASP_FAKE_CODEX_UA", "grasp/0.170.0")
	check(false)
	t.Setenv("GRASP_FAKE_CODEX_UA", "grasp/0.177.4 (Linux)")
	t.Setenv("GRASP_FAKE_CODEX_REJECT_DYNAMIC", "1")
	check(false)
}

func TestDynamicRequestsRequireOriginalTurnReceipt(t *testing.T) {
	var calls int
	turn := &activeTurn{done: make(chan turnEnd, 1), bound: make(chan struct{}), platform: func(name string, args json.RawMessage) json.RawMessage {
		calls++
		if name != "get_history" || string(args) != "{}" {
			t.Error("wrong invocation")
		}
		return json.RawMessage(`{"content":[{"type":"text","text":"page"}]}`)
	}}
	s := &session{threadID: "root", turn: turn}
	request := func(thread, id, name string) toolReply {
		return s.invokePlatform(json.RawMessage(fmt.Sprintf(`{"params":{"threadId":%q,"turnId":%q,"callId":"call","tool":%q,"arguments":{}}}`, thread, id, name)))
	}
	const tool = "grasp-tool_get_history"
	early := make(chan toolReply, 1)
	go func() { early <- request("root", "next", tool) }()
	s.bindTurn(turn, "next")
	if res := <-early; !res.Success || res.Content[0].Text == nil || *res.Content[0].Text != "page" {
		t.Fatal("lost current call")
	}
	for _, p := range [][3]string{{"root", "previous", tool}, {"root", "", tool}, {"child", "next", tool}, {"", "next", tool}, {"root", "next", "other"}} {
		if request(p[0], p[1], p[2]).Success {
			t.Fatal("accepted stale or unrelated call")
		}
	}
	s.applyNotification(notification{Method: "turn/completed", Params: json.RawMessage(`{"threadId":"root","turn":{"id":"next","status":"completed"}}`)})
	if request("root", "next", tool).Success || calls != 1 {
		t.Fatal("accepted call after turn/completed")
	}
}

func TestDynamicExternalActionReceipt(t *testing.T) {
	var r recorder
	s := &session{threadID: "root", turn: &activeTurn{id: "now", streamed: map[string]bool{}}, onEvent: r.add}
	for _, method := range []string{"item/started", "item/completed"} {
		s.applyNotification(notification{Method: method, Params: json.RawMessage(`{"threadId":"root","turnId":"now","item":{"id":"send","type":"dynamicToolCall","tool":"grasp-tool_send_artifact","success":false,"contentItems":[{"type":"inputText","text":"denied"}]}}`)})
	}
	starts, ends := r.updates("tool_call"), r.updates("tool_call_update")
	if len(starts) != 1 || starts[0]["externalAction"] != "send" || starts[0]["title"] != "grasp-tool/send_artifact" || len(ends) != 1 || ends[0]["status"] != "failed" || ends[0]["rawOutput"] == nil {
		t.Fatalf("lost dispatch or receipt: %v %v", starts, ends)
	}
}

func TestPlatformForkSourcePreservesHistory(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "sessions")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	s := &session{env: []string{"CODEX_HOME=" + home}, opts: provider.OpenOptions{StateDir: home, ResumeSessionID: "root", PlatformTools: []provider.PlatformTool{{Name: "keep", Description: "new schema", InputSchema: json.RawMessage(`{"type":"object"}`)}}}}
	path := filepath.Join(dir, "root.jsonl")
	original := `{"type":"session_meta","payload":{"id":"root","history_mode":"paginated","dynamic_tools":[{"name":"grasp-tool_old"}],"untouched":123}}`
	history := "\n" + strings.Repeat("x", 5<<20) + "\n"
	if err := os.WriteFile(path, []byte(original+history), 0600); err != nil {
		t.Fatal(err)
	}
	for _, native := range []bool{true, false} {
		tmp, err := s.forkSource(path, native)
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(tmp)
		if err != nil {
			t.Fatal(err)
		}
		meta, _, _ := bytes.Cut(data, []byte("\n"))
		if !bytes.HasSuffix(data, []byte(history)) || !bytes.Contains(meta, []byte(`"untouched":123`)) ||
			bytes.Contains(meta, []byte("grasp-tool_old")) || bytes.Contains(meta, []byte("history_mode")) ||
			bytes.Contains(meta, []byte("new schema")) != native || bytes.Contains(meta, []byte("dynamic_tools")) != native {
			t.Fatalf("unexpected fork metadata %s", meta)
		}
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != original+history {
		t.Fatal("modified original thread")
	}
	for _, bad := range []string{filepath.Join(home, "root.jsonl"), path} {
		s.opts.ResumeSessionID = "other"
		if _, err := s.forkSource(bad, true); err == nil {
			t.Fatal("accepted unrelated thread")
		}
	}
}

func TestPlatformColdRestoreOnlyResetsMissingThread(t *testing.T) {
	t.Setenv("GRASP_FAKE_CODEX_UA", "grasp/0.177.4 (Linux)")
	s, _ := open(t, provider.OpenOptions{ResumeSessionID: "thread-gone", StateDir: t.TempDir()})
	if s.SessionID() != "thread-new" || s.ContinuedFrom() != "" {
		t.Fatal("cold restore retained a missing thread")
	}
	for _, msg := range []string{"cannot resume paginated thread with stale path", "thread not loaded: other", "unsupported configuration"} {
		if missingThread(&acp.RPCError{Code: rpcInvalidRequest, Message: msg}, "thread-gone") {
			t.Fatalf("would reset history on %q", msg)
		}
	}
}
