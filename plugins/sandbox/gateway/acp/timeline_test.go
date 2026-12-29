package acp

import (
	"encoding/json"
	"strings"
	"testing"
)

func msgChunk(r *ChatResult, s string) {
	dispatchSessionUpdate("agent_message_chunk", map[string]any{"content": map[string]any{"text": s}}, r)
}

func identifiedChunk(r *ChatResult, id, text string) {
	dispatchSessionUpdate("agent_message_chunk", map[string]any{"messageId": id, "content": map[string]any{"text": text}}, r)
}

func thoughtChunk(r *ChatResult, s string) {
	dispatchSessionUpdate("agent_thought_chunk", map[string]any{"content": s}, r)
}

func TestReplyKeepsToolArrivalOrder(t *testing.T) {
	r := &ChatResult{}
	thoughtChunk(r, "先看")
	thoughtChunk(r, "仓库")
	dispatchSessionUpdate("tool_call", map[string]any{"toolCallId": "t1", "title": "Shell", "status": "in_progress",
		"rawInput": map[string]any{"command": "ls   -la\n/src"}}, r)
	msgChunk(r, "看到了")
	msgChunk(r, "。")
	dispatchSessionUpdate("tool_call", map[string]any{"toolCallId": "t2", "title": "Read", "rawInput": map[string]any{"path": "a.go"}}, r)
	dispatchSessionUpdate("tool_call_update", map[string]any{"toolCallId": "t1", "status": "completed",
		"rawOutput": map[string]any{"stdout": "file.txt", "stderr": "warn"}}, r)
	thoughtChunk(r, "再想想")
	msgChunk(r, "完成")

	tools := (&Reply{r: *r}).Tools()
	if len(tools) != 2 || tools[0].Title != "Shell" || tools[0].Status != "completed" || tools[0].Output != "file.txt\nwarn" || tools[1].Title != "Read" {
		t.Fatalf("tool update must land on the first call: %+v", tools)
	}
	if r.Narration != "看到了。\n\n完成" || r.Thought != "先看仓库再想想" || len(r.ToolCalls) != 2 {
		t.Fatalf("aggregated content changed: %q %q %d", r.Narration, r.Thought, len(r.ToolCalls))
	}
}

func TestNarrationParagraphs(t *testing.T) {
	r := &ChatResult{}
	dispatchSessionUpdate("tool_call", map[string]any{"toolCallId": "t0", "title": "Read"}, r)
	msgChunk(r, "I'll run it.\n")
	dispatchSessionUpdate("usage_update", map[string]any{"used": 10}, r)
	msgChunk(r, "Now.")
	dispatchSessionUpdate("tool_call", map[string]any{"toolCallId": "t1", "title": "Shell"}, r)
	identifiedChunk(r, "final", "Done")
	r.addSteer(json.RawMessage(`{"text":"also"}`))
	identifiedChunk(r, "final", "Also done")
	if want := "I'll run it.\nNow.\n\nDone\n\nAlso done"; r.Narration != want {
		t.Fatalf("narration = %q, want %q", r.Narration, want)
	}
}

func TestReplyKeepsClosingMessageAcrossLongToolSequences(t *testing.T) {
	r := &ChatResult{}
	msgChunk(r, "first")
	r.sealSegment()
	msgChunk(r, "closing")
	for range 125 {
		dispatchSessionUpdate("tool_call", map[string]any{"title": "Read"}, r)
	}
	if r.VisibleText() != "first\n\nclosing" || len(r.ToolCalls) != 125 {
		t.Fatalf("reply = %q, tool count = %d", r.VisibleText(), len(r.ToolCalls))
	}
}

func TestToolDetail(t *testing.T) {
	in := toolDetail(json.RawMessage(`{"path":"a","api_key":"k","nested":{"Password":"p","ok":"token=abcdefghij"}}`))
	if strings.Contains(in, `"k"`) || strings.Contains(in, `"p"`) || strings.Contains(in, "abcdefghij") || !strings.Contains(in, `"path": "a"`) {
		t.Fatalf("input not redacted: %s", in)
	}
	cases := map[string]string{
		`"plain out"`: "plain out",
		`[{"type":"text","text":"x"},{"text":"y"}]`: "xy",
		`{"output":"o"}`:             "o",
		`{"stdout":"","stderr":"e"}`: "e",
		`{"content":[{"text":"c"}]}`: "c",
		`{}`:                         "",
		`null`:                       "",
		`bad`:                        "",
		`{"exitCode":0}`:             "{\n  \"exitCode\": 0\n}",
	}
	for raw, want := range cases {
		if got := toolDetail(json.RawMessage(raw)); got != want {
			t.Errorf("toolDetail(%s) = %q, want %q", raw, got, want)
		}
	}
	if toolDetail(nil) != "" {
		t.Fatal("empty raw")
	}
	long := toolDetail(json.RawMessage(`"` + strings.Repeat("x", maxToolDetail+50) + `"`))
	if !strings.HasSuffix(long, "…(truncated)") {
		t.Fatal("long detail must be truncated")
	}
	deep := map[string]any{}
	cur := deep
	for range 12 {
		next := map[string]any{}
		cur["n"] = next
		cur = next
	}
	buf, _ := json.Marshal(deep)
	if !strings.Contains(toolDetail(buf), "…") {
		t.Fatal("deep input must be cut")
	}
}

func TestToolDurationAndPlanUpdates(t *testing.T) {
	r := &ChatResult{}
	dispatchSessionUpdate("tool_call", map[string]any{"toolCallId": "p", "title": "Update todos",
		"rawInput": map[string]any{"todos": []any{map[string]any{"content": "x"}}}}, r)
	dispatchSessionUpdate("tool_call_update", map[string]any{"toolCallId": "p", "status": "completed"}, r)
	dispatchSessionUpdate("tool_call", map[string]any{"toolCallId": "s", "title": "Shell", "rawInput": map[string]any{"command": "npm ci"}}, r)
	dispatchSessionUpdate("tool_call_update", map[string]any{"toolCallId": "s", "status": "completed", "durationMs": float64(42000)}, r)
	dispatchSessionUpdate("tool_call", map[string]any{"toolCallId": "n", "title": "Read", "duration_ms": "1500"}, r)
	dispatchSessionUpdate("tool_call", map[string]any{"toolCallId": "z", "title": "Grep", "durationMs": "soon"}, r)

	if len(r.ToolCalls) != 3 {
		t.Fatalf("plan tool updates must stay folded into the plan: %+v", r.ToolCalls)
	}
	parts := r.ToolCalls
	if len(parts) != 3 || parts[0].Title != "Shell" || parts[0].DurationMs != 42000 || parts[1].DurationMs != 1500 || parts[2].DurationMs != 0 {
		t.Fatalf("durations: %+v", parts)
	}
}
