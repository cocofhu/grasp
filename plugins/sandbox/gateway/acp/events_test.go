package acp

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/cocofhu/grasp/plugins/identity/audit/api/redact"
)

// dispatchEventData decodes and applies one frame of this client's turn.
func (c *ACPClient) dispatchEventData(raw json.RawMessage, result *ChatResult) bool {
	return c.applyFrame(c.decode(raw), result)
}

func TestNormalizeKindString(t *testing.T) {
	cases := map[string]string{
		"agentMessageChunk": "agent_message_chunk",
		"tool-call":         "tool_call",
		"plan":              "plan",
		"":                  "",
	}
	for in, want := range cases {
		if got := normalizeKindString(in); got != want {
			t.Errorf("normalizeKindString(%q) = %q want %q", in, got, want)
		}
	}
}

func TestIsToolKind(t *testing.T) {
	for _, k := range []string{"tool_call", "tool_call_update", "mcp_tool_call", "mcp_tool_call_update"} {
		if !isToolKind(ACPSessionUpdate(k)) {
			t.Errorf("isToolKind(%q) should be true", k)
		}
	}
	if isToolKind("plan") || isToolKind("toolcall_update") || isToolKind("foo_tool_call_bar") {
		t.Error("unrecognized update classified as a tool")
	}
}

func TestDispatchSessionUpdateKinds(t *testing.T) {
	r := &ChatResult{}
	dispatchSessionUpdate("agent_message_chunk", map[string]any{"content": map[string]any{"text": "msg"}}, r)
	dispatchSessionUpdate("agent_thought_chunk", map[string]any{"content": "thinking"}, r)
	dispatchSessionUpdate("available_commands_update", map[string]any{"availableCommands": []any{map[string]any{"name": "build"}}}, r)
	dispatchSessionUpdate("tool_call", map[string]any{"toolCallId": "t1", "title": "run", "status": "in_progress"}, r)
	dispatchSessionUpdate("tool_call_update", map[string]any{"toolCallId": "t1", "status": "completed"}, r)
	dispatchSessionUpdate("current_mode_update", map[string]any{}, r) // silent meta

	if r.Narration != "msg" {
		t.Errorf("narration = %q", r.Narration)
	}
	if r.Thought != "thinking" {
		t.Errorf("thought = %q", r.Thought)
	}
	if len(r.Commands) != 1 || r.Commands[0].Name != "build" {
		t.Errorf("commands = %+v", r.Commands)
	}
	if len(r.ToolCalls) != 1 || r.ToolCalls[0].Status != "completed" {
		t.Errorf("toolcalls = %+v", r.ToolCalls)
	}
}

func TestDispatchPlanToolAndUpdate(t *testing.T) {
	r := &ChatResult{}
	// A native plan session_update.
	dispatchSessionUpdate("plan", map[string]any{"entries": []any{
		map[string]any{"content": "step 1", "status": "pending"},
	}}, r)
	if r.Plan == nil || len(r.Plan.Entries) != 1 || r.Plan.Entries[0].Content != "step 1" {
		t.Fatalf("plan = %+v", r.Plan)
	}
	// A plan-named tool call carrying entries in rawInput.
	r2 := &ChatResult{}
	dispatchSessionUpdate("tool_call", map[string]any{
		"title":    "update_todos",
		"rawInput": json.RawMessage(`{"entries":[{"content":"a","status":"completed"}]}`),
	}, r2)
	if r2.Plan == nil || len(r2.Plan.Entries) != 1 {
		t.Errorf("plan-from-tool = %+v", r2.Plan)
	}
}

func TestExtractContentText(t *testing.T) {
	if got := extractContentText("plain"); got != "plain" {
		t.Errorf("string = %q", got)
	}
	if got := extractContentText(map[string]any{"text": "t"}); got != "t" {
		t.Errorf("map.text = %q", got)
	}
	if got := extractContentText(map[string]any{"parts": []any{map[string]any{"text": "a"}, map[string]any{"text": "b"}}}); got != "ab" {
		t.Errorf("parts = %q", got)
	}
	if got := extractContentText([]any{"x", "y"}); got != "xy" {
		t.Errorf("array = %q", got)
	}
	if got := extractContentText(nil); got != "" {
		t.Errorf("nil = %q", got)
	}
}

func TestTruncateTextEvents(t *testing.T) {
	if redact.TruncateBytes("abc", 5, "…(truncated)") != "abc" {
		t.Error("short unchanged")
	}
	if got := redact.TruncateBytes("abcdef", 3, "…(truncated)"); got != "abc…(truncated)" {
		t.Errorf("TruncateBytes = %q", got)
	}
}

func TestLongRepliesPreserveTextAcrossSegments(t *testing.T) {
	for _, text := range []string{"short", strings.Repeat("m", 8000), strings.Repeat("中文", 12000) + "END"} {
		var result ChatResult
		thoughtChunk(&result, text)
		msgChunk(&result, text)
		result.sealSegment()
		thoughtChunk(&result, text)
		msgChunk(&result, text)
		if result.Thought != text || result.Segments[0].Thought != text || result.VisibleText() != text+"\n\n"+text || !utf8.ValidString(result.VisibleText()) {
			t.Fatalf("lost content at %d bytes", len(text))
		}
	}
}

func TestDispatchFrameIgnoresBarePayload(t *testing.T) {
	r := &ChatResult{}
	dispatchFrame(json.RawMessage(`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"agent_message_chunk","content":{"text":"A"}}}}`), r)
	dispatchFrame(json.RawMessage(`{"type":"session_update","update":{"sessionUpdate":"agent_message_chunk","content":{"text":"B"}}}`), r)
	dispatchFrame(json.RawMessage(`not json`), r) // ignored
	if r.Narration != "A" {
		t.Errorf("narration = %q", r.Narration)
	}
}

func TestACPClientHelpers(t *testing.T) {
	// Empty host defaults to loopback.
	c := NewACPClient("", 8765)
	if c.host != "127.0.0.1" || c.port != 8765 {
		t.Fatalf("client = %+v", c)
	}
	c.WithSession("/root/workspace", nil).WithIdleTimeoutFunc(func() time.Duration { return time.Second })
	if c.cwd != "/root/workspace" || c.agentIdle() != time.Second {
		t.Errorf("session/idle not set: %+v", c)
	}
	if c.IsConnected() || c.SessionID() != "" {
		t.Error("fresh client should be disconnected")
	}
}

func TestHasContent(t *testing.T) {
	if hasContent(nil) {
		t.Error("nil -> false")
	}
	if hasContent(&ChatResult{}) {
		t.Error("empty -> false")
	}
	if !hasContent(&ChatResult{Narration: "x"}) {
		t.Error("narration -> true")
	}
	if !hasContent(&ChatResult{Plan: &ACPPlan{}}) {
		t.Error("plan -> true")
	}
	if !hasContent(&ChatResult{ToolCalls: []ACPToolCall{{ID: "t"}}}) {
		t.Error("toolcalls -> true")
	}
}

func TestExtractPlanEntriesAndCommands(t *testing.T) {
	// entries key.
	if e := extractPlanEntries(map[string]any{"entries": []any{map[string]any{"content": "a"}}}); len(e) != 1 {
		t.Errorf("entries = %+v", e)
	}
	// steps fallback.
	if e := extractPlanEntries(map[string]any{"steps": []any{map[string]any{"title": "b"}}}); len(e) != 1 {
		t.Errorf("steps = %+v", e)
	}
	// commands via availableCommands + fallback + non-list.
	if cs := extractCommands(map[string]any{"availableCommands": []any{map[string]any{"name": "build"}}}); len(cs) != 1 || cs[0].Name != "build" {
		t.Errorf("availableCommands = %+v", cs)
	}
	if cs := extractCommands(map[string]any{"commands": []any{map[string]any{"command": "run", "summary": "s"}}}); len(cs) != 1 {
		t.Errorf("commands = %+v", cs)
	}
	if extractCommands(map[string]any{"commands": "not-a-list"}) != nil {
		t.Error("non-list commands -> nil")
	}
	if extractCommands(map[string]any{"commands": []any{map[string]any{"name": ""}}}) != nil {
		t.Error("nameless command dropped -> nil")
	}
}

func TestMergeNestedVariants(t *testing.T) {
	if mergeNested(nil) != nil {
		t.Error("nil in -> nil out")
	}
	// snake_case nested object lifted up; no clobber of existing keys.
	out := mergeNested(map[string]any{
		"session_update": map[string]any{"a": 1, "b": 2},
		"b":              99,
	})
	if out["a"] != 1 || out["b"] != 99 {
		t.Errorf("mergeNested lift/clobber = %+v", out)
	}
	if _, ok := out["session_update"]; ok {
		t.Error("session_update should be deleted after lift")
	}
	// No nested object -> passthrough copy.
	out2 := mergeNested(map[string]any{"x": 1})
	if out2["x"] != 1 {
		t.Errorf("passthrough = %+v", out2)
	}
}

func TestNormalizeStatusAll(t *testing.T) {
	cases := map[string]string{
		"":            "pending",
		"in_progress": "in_progress", "completed": "completed", "cancelled": "cancelled",
		"in-progress": "pending", "done": "pending", "weird": "pending",
	}
	for in, want := range cases {
		if got := normalizeStatus(in); string(got) != want {
			t.Errorf("normalizeStatus(%q) = %q want %q", in, got, want)
		}
	}
}

func TestExtractPlanEntriesFromRaw(t *testing.T) {
	if extractPlanEntriesFromRaw(nil) != nil {
		t.Error("empty -> nil")
	}
	if extractPlanEntriesFromRaw(json.RawMessage(`bad`)) != nil {
		t.Error("bad json -> nil")
	}
	if e := extractPlanEntriesFromRaw(json.RawMessage(`{"todos":[{"content":"c","status":"in_progress"}]}`)); len(e) != 1 || e[0].Status != "in_progress" {
		t.Errorf("todos = %+v", e)
	}
	if e := extractPlanEntriesFromRaw(json.RawMessage(`{"steps":[{"title":"s"}]}`)); len(e) != 1 || e[0].Content != "s" {
		t.Errorf("steps = %+v", e)
	}
	if extractPlanEntriesFromRaw(json.RawMessage(`{"other":1}`)) != nil {
		t.Error("no plan keys -> nil")
	}
}

func TestNormalizeSessionUpdate(t *testing.T) {
	if k, f := normalizeSessionUpdate(nil); k != "" || f != nil {
		t.Error("empty update")
	}
	if k, _ := normalizeSessionUpdate(json.RawMessage(`bad`)); k != "" {
		t.Error("bad json")
	}
	k, flat := normalizeSessionUpdate(json.RawMessage(`{"sessionUpdate":"agentMessageChunk","content":{"text":"x"}}`))
	if k != "agent_message_chunk" || flat["content"] == nil {
		t.Errorf("normalize = %q %+v", k, flat)
	}
}

func TestDispatchEventDataMalformed(t *testing.T) {
	c := NewACPClient("127.0.0.1", 1)
	if c.dispatchEventData(json.RawMessage(`not json`), &ChatResult{}) {
		t.Error("malformed envelope should not signal done")
	}
	if c.dispatchEventData(json.RawMessage(`{"op":"event","data":{"type":"prompt_done"}}`), &ChatResult{}) != true {
		t.Error("prompt_done should signal done")
	}
	if c.dispatchEventData(json.RawMessage(`{"op":"other"}`), &ChatResult{}) {
		t.Error("non-event op should not signal done")
	}
}
