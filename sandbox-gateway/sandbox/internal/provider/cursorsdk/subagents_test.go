package cursorsdk

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"backend/internal/provider"
)

const cursorTaskStart = `{"type":"tool-call-started","callId":"outer","toolCall":{"type":"task","args":{"description":"Check preview","prompt":"PRIVATE","subagentType":{"name":"Explore"}}}}`

func taskSession(t *testing.T) (*session, func(string), *[]map[string]any) {
	t.Helper()
	var events []map[string]any
	s := newSession(provider.OpenOptions{}, nil, func(raw json.RawMessage) {
		t.Helper()
		if strings.Contains(string(raw), "PRIVATE") {
			t.Fatalf("private data in task frame")
		}
		var frame struct {
			SessionID string
			Update    map[string]any
		}
		if err := json.Unmarshal(raw, &frame); err != nil {
			t.Fatal(err)
		}
		if frame.SessionID != "parent" {
			t.Fatalf("wrong session id %q", frame.SessionID)
		}
		events = append(events, frame.Update)
	}, nil, selection{})
	s.agentID = "parent"
	s.env = []string{"MOCK_API_KEY=PRIVATEenv"}
	s.turn = &activeTurn{}
	send := func(delta string) { s.onEvent(json.RawMessage(`{"type":"delta","update":` + delta + `}`)) }
	return s, send, &events
}

func TestCursorNestedTask(t *testing.T) {
	s, send, out := taskSession(t)
	send(`{"type":"text-delta","text":"[preview]("}`)
	send(cursorTaskStart)
	if !s.openTools["outer"] {
		t.Fatal("lost the parent tool's steering barrier")
	}
	for _, frame := range []string{
		cursorTaskStart,
		`{"type":"tool-call-delta","callId":"other","taskUpdate":{"type":"text-delta","text":"PRIVATE"}}`,
		`{"type":"tool-call-delta","callId":"outer","taskUpdate":{"type":"text-delta","text":"PRIVATE planning"}}`,
		`{"type":"tool-call-delta","callId":"outer","taskUpdate":{"type":"tool-call-started","callId":"inside","toolCall":{"type":"shell","args":{"command":"PRIVATE"}}}}`,
		`{"type":"tool-call-delta","callId":"outer","taskUpdate":{"type":"tool-call-completed","callId":"inside","toolCall":{"type":"shell","result":{"status":"error","error":{"message":"PRIVATE"}}}}}`,
		`{"type":"tool-call-delta","callId":"outer","taskUpdate":{"type":"thinking-delta","text":"PRIVATE"}}`,
		`{"type":"tool-call-delta","callId":"outer","taskUpdate":{"type":"model-call-completed","usage":{"inputTokens":83}}}`,
		`{"type":"tool-call-delta","callId":"outer","taskUpdate":{"type":"tool-call-delta","callId":"nested","taskUpdate":{"type":"text-delta","text":"PRIVATE"}}}`,
		`{"type":"tool-call-delta","callId":"outer","taskUpdate":{"type":"text-delta","text":"Fixed. PRIVATEenv Bear"}}`,
		`{"type":"tool-call-delta","callId":"outer","taskUpdate":{"type":"text-delta","text":"er PRIVATE"}}`,
		`{"type":"tool-call-completed","callId":"outer","toolCall":{"type":"task","result":{"status":"success","value":{"isBackground":false,"conversationSteps":[{"text":"PRIVATE"}],"transcriptPath":"PRIVATE"}}}}`,
		`{"type":"tool-call-delta","callId":"outer","taskUpdate":{"type":"text-delta","text":"PRIVATE late"}}`,
		`{"type":"text-delta","text":"/preview/)"}`,
	} {
		send(frame)
	}
	events := *out
	if len(events) != 6 || len(s.openTools) > 0 || s.turn.calls.InputTokens != 0 {
		t.Fatalf("events=%v tools=%v usage=%v", events, s.openTools, s.turn.calls)
	}
	if events[0]["messageId"] != "cursor-0" || events[5]["messageId"] != events[0]["messageId"] {
		t.Fatal("child split the parent message")
	}
	children := make([]map[string]any, 0, 4)
	for _, frame := range events[1:5] {
		child, ok := frame["subagent"].(map[string]any)
		if !ok || frame["sessionUpdate"] != "subagent_update" || child["id"] != "outer" {
			t.Fatalf("invalid child frame: %+v", frame)
		}
		children = append(children, child)
	}
	if children[0]["name"] != "Explore" || children[0]["prompt"] != "Check preview" || children[1]["toolTitle"] != "Shell" || children[1]["toolId"] != "inside" || children[2]["toolStatus"] != "failed" || children[3]["status"] != "completed" || !strings.HasPrefix(children[3]["result"].(string), "Fixed.") {
		t.Fatalf("wrong timeline %v", children)
	}
}

func TestCursorTaskLaunchIsNotSuccess(t *testing.T) {
	for _, tc := range []struct{ result, status string }{
		{`{"status":"success","value":{"isBackground":true}}`, "unknown"},
		{`{"status":"success","value":{"conversationSteps":[]}}`, "unknown"},
		{`{"status":"error","error":{"message":"PRIVATE"}}`, "failed"},
		{`null`, "unknown"},
	} {
		s, send, out := taskSession(t)
		send(cursorTaskStart)
		send(`{"type":"tool-call-delta","callId":"outer","taskUpdate":{"type":"text-delta","text":"PRIVATE"}}`)
		send(`{"type":"tool-call-completed","callId":"outer","toolCall":{"type":"task","result":` + tc.result + `}}`)
		s.endTurn()
		if len(*out) != 2 {
			t.Fatalf("events %v", *out)
		}
		child := (*out)[1]["subagent"].(map[string]any)
		if child["status"] != tc.status || child["result"] != nil {
			t.Fatalf("task result %v", child)
		}
	}
}

func TestCursorTaskScopedToActiveTurn(t *testing.T) {
	s, send, out := taskSession(t)
	send(cursorTaskStart)
	s.endTurn()
	s.turn = &activeTurn{}
	send(`{"type":"tool-call-delta","callId":"outer","taskUpdate":{"type":"tool-call-started","callId":"inside","toolCall":{"type":"shell"}}}`)
	send(`{"type":"tool-call-completed","callId":"outer","toolCall":{"type":"task","result":{"status":"success","value":{"isBackground":false}}}}`)
	s.turn.ended = true
	send(cursorTaskStart)
	if len(*out) != 2 || (*out)[1]["subagent"].(map[string]any)["status"] != "unknown" || len(s.openTools) != 0 {
		t.Fatalf("stale task %v", *out)
	}
}

func TestCursorTaskBoundsReport(t *testing.T) {
	var task cursorTask
	task.onDelta("agent", &taskUpdate{Type: "text-delta", Text: strings.Repeat("€", 20000)}, nil)
	if task.report.Len() > maxTaskReport+len("…") || !utf8.ValidString(task.report.String()) {
		t.Fatalf("report length %d", task.report.Len())
	}
}

func TestCursorTruncatedTaskRedactsBoundary(t *testing.T) {
	s, send, out := taskSession(t)
	s.env = append(s.env, "ANOTHER_TOKEN=PRIVATE multiple words")
	send(cursorTaskStart)
	payload := strings.Repeat("ok ", (maxTaskReport-10)/3)
	send(`{"type":"tool-call-delta","callId":"outer","taskUpdate":{"type":"text-delta","text":"` + payload + `PRIVATE multiple"}}`)
	send(`{"type":"tool-call-delta","callId":"outer","taskUpdate":{"type":"text-delta","text":" words"}}`)
	send(`{"type":"tool-call-completed","callId":"outer","toolCall":{"type":"task","result":{"status":"success","value":{"isBackground":false}}}}`)
	child := (*out)[1]["subagent"].(map[string]any)
	if got := child["result"].(string); !strings.HasSuffix(got, "…") || !strings.HasPrefix(got, "ok ") {
		t.Fatal("lost safe prefix or truncation marker")
	}
}
