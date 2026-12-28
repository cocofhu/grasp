package acp

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
)

func TestReplyReadsEventEnvelopes(t *testing.T) {
	var p Reply
	for _, raw := range []string{
		`not json`,
		`{"op":"queue_state","busy":true}`,
		`{"op":"event","opId":"g-1","data":{"type":"session_update","update":{"sessionUpdate":"agent_message_chunk","content":{"text":"Plan:"}}}}`,
		`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"agent_thought_chunk","content":{"text":"hm"}}}}`,
		`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"agentMessageChunk","content":[{"text":"a"},{"text":"b"}]}}}`,
		`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"tool_call","toolCallId":"t","title":"npm test","status":"in_progress"}}}`,
		`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"tool_call_update","toolCallId":"t","status":"completed","content":[{"type":"content","content":{"type":"text","text":"42 passed"}},{"type":"content","content":{"type":"image","data":"binary"}}]}}}`,
		`{"op":"event","data":{"type":"user_steer","text":"also"}}`,
		`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"agent_message_chunk","content":{"text":"done"}}}}`,
		`{"op":"event","data":{"type":"prompt_done","stopReason":"end_turn"}}`,
	} {
		p.Add(json.RawMessage(raw))
	}
	if want := "Plan:\n\nab\n\ndone"; p.Text() != want {
		t.Fatalf("text = %q, want %q", p.Text(), want)
	}
	tools := p.Tools()
	if len(tools) != 1 || tools[0].ID != "t" || tools[0].Title != "npm test" || tools[0].Status != "completed" {
		t.Fatalf("tools = %+v", tools)
	}
	if tools[0].Output != "42 passed" || strings.Contains(tools[0].Output, "binary") {
		t.Fatalf("tool output = %q", tools[0].Output)
	}
}

func TestDecodeFrame(t *testing.T) {
	if f := decodeFrame(json.RawMessage(`[1]`)); f.Op != "" {
		t.Fatalf("malformed = %+v", f)
	}
	f := decodeFrame(json.RawMessage(`{"op":"cancel_ack","opId":"g-1","status":"removed"}`))
	if f.Op != "cancel_ack" || f.OpID != "g-1" || f.Status != "removed" || f.ev.Type != "" {
		t.Fatalf("control frame = %+v", f)
	}
	f = decodeFrame(json.RawMessage(`{"type":"prompt_begin","opId":"g-2"}`))
	if f.Op != "" || f.ev.Type != "" {
		t.Fatalf("bare event accepted: %+v", f)
	}
}

func foldFrames(frames ...string) *Reply {
	var p Reply
	for _, raw := range frames {
		p.Add(json.RawMessage(raw))
	}
	return &p
}

func updateFrame(u string) string {
	return `{"op":"event","data":{"type":"session_update","update":` + u + `}}`
}

func TestReplyParagraphFollowsMessageID(t *testing.T) {
	for name, frames := range map[string][]string{
		"tool updated between texts": {
			updateFrame(`{"sessionUpdate":"tool_call","toolCallId":"a","title":"A","status":"in_progress"}`),
			updateFrame(`{"sessionUpdate":"agent_message_chunk","messageId":"progress","content":{"text":"Working."}}`),
			updateFrame(`{"sessionUpdate":"tool_call_update","toolCallId":"a","status":"completed"}`),
			updateFrame(`{"sessionUpdate":"agent_message_chunk","messageId":"final","content":{"text":"Done."}}`),
		},
		"tool started between texts": {
			updateFrame(`{"sessionUpdate":"agent_message_chunk","messageId":"progress","content":{"text":"Working."}}`),
			updateFrame(`{"sessionUpdate":"tool_call","toolCallId":"a","title":"A","status":"completed"}`),
			updateFrame(`{"sessionUpdate":"agent_message_chunk","messageId":"final","content":{"text":"Done."}}`),
		},
	} {
		p := foldFrames(frames...)
		if p.Text() != "Working.\n\nDone." {
			t.Fatalf("%s: text = %q", name, p.Text())
		}
		var messages []string
		for _, part := range p.r.AcpEvents()[len(p.r.AcpEvents())-1].Parts {
			if part.Kind == "message" {
				messages = append(messages, part.Text)
			}
		}
		if strings.Join(messages, "|") != "Working.|Done." {
			t.Fatalf("%s: timeline messages = %q", name, messages)
		}
	}
}

func TestReplyTextSpansContinuations(t *testing.T) {
	p := foldFrames(
		updateFrame(`{"sessionUpdate":"agent_message_chunk","content":{"text":"first"}}`),
		`{"op":"event","data":{"type":"turn_segment"}}`,
		updateFrame(`{"sessionUpdate":"agent_message_chunk","content":{"text":"second"}}`),
	)
	if p.Text() != "first\n\nsecond" {
		t.Fatalf("text = %q", p.Text())
	}
}

func TestReplyKeepsEverySteer(t *testing.T) {
	frames := []string{`{"op":"event","data":{"type":"user_steer","text":"use React"}}`}
	for i := range MaxTimelineSteps + 5 {
		frames = append(frames, updateFrame(fmt.Sprintf(`{"sessionUpdate":"tool_call","toolCallId":"t%d","title":"ls","status":"completed"}`, i)))
	}
	frames = append(frames, `{"op":"event","data":{"type":"turn_segment"}}`, `{"op":"event","data":{"type":"user_steer","text":"and Vite"}}`)
	if got := foldFrames(frames...).Steers(); strings.Join(got, "|") != "use React|and Vite" {
		t.Fatalf("steers = %q", got)
	}
}

func TestReplyReplaysALoggedDiagnostic(t *testing.T) {
	var r ChatResult
	for _, raw := range []string{
		`{"op":"event","data":{"op":"raw","type":"error_text","text":"model quota exhausted"}}`,
		`{"op":"event","data":{"type":"prompt_done","stopReason":"failed"}}`,
	} {
		dispatchFrame(json.RawMessage(raw), &r)
	}
	if !r.Failed || r.ErrorText != "model quota exhausted" {
		t.Fatalf("failed=%v error=%q", r.Failed, r.ErrorText)
	}
}

func TestReplyToolOutputOmitsMediaBytes(t *testing.T) {
	p := foldFrames(updateFrame(`{"sessionUpdate":"tool_call","toolCallId":"s","title":"screenshot","status":"completed","content":[{"type":"content","content":{"type":"image","mimeType":"image/png","data":"iVBORw0KGgoAAAANSUhEUg"}}]}`))
	out := p.Tools()[0].Output
	if strings.Contains(out, "iVBORw0KGgo") || !strings.Contains(out, "image/png") {
		t.Fatalf("output = %q", out)
	}
}

func TestAggregateFrames(t *testing.T) {
	frames := []json.RawMessage{
		json.RawMessage(`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"agent_message_chunk","content":{"text":"hello"}}}}`),
		json.RawMessage(`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"agent_thought_chunk","content":{"text":"think"}}}}`),
		json.RawMessage(`not-json`),
	}
	ev := AggregateFrames(frames)
	if len(ev) == 0 {
		t.Fatal("expected aggregated events")
	}
}

// AggregateFrames folds raw event frames into AcpEvents.
func AggregateFrames(frames []json.RawMessage) []messageapi.AcpEvent {
	result := &ChatResult{}
	for _, frame := range frames {
		dispatchFrame(frame, result)
	}
	return result.AcpEvents()
}

func TestReplyKeepsTextAcrossTools(t *testing.T) {
	for _, id := range []string{"", "reply"} {
		for _, pieces := range [][2]string{{"[link](https://example.", "org/check)"}, {"`git sta", "tus`"}, {"```go\nfmt.", "Println()\n```"}, {"查看", "结果"}} {
			var r ChatResult
			dispatchSessionUpdate("tool_call", map[string]any{"toolCallId": "one", "title": "Read"}, &r)
			identifiedChunk(&r, id, pieces[0])
			dispatchSessionUpdate("tool_call_update", map[string]any{"toolCallId": "one", "status": "completed"}, &r)
			dispatchSessionUpdate("tool_call", map[string]any{"toolCallId": "two", "title": "Search"}, &r)
			identifiedChunk(&r, id, pieces[1])
			parts := timelineOf(t, &r)
			want := pieces[0] + pieces[1]
			if r.VisibleText() != want || len(parts) != 3 || parts[1].Text != want || parts[0].Status != "completed" || parts[2].Title != "Search" {
				t.Fatalf("text=%q timeline=%+v", r.VisibleText(), parts)
			}
		}
	}
}
