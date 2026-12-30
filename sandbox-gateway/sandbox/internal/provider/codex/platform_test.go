package codex

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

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
	id := check(true)
	opts.ResumeSessionID = "legacy"
	check(false)
	opts.ResumeSessionID = id
	check(true)
	opts.PlatformTools[0].Name = "set_preview"
	check(false)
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
