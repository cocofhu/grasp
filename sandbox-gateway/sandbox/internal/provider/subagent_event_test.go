package provider

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestSubagentObservation(t *testing.T) {
	e := SubagentEvent{ID: "review/1", RunID: "task-1", Name: "Review", Status: "running", Prompt: "public hiddenvalue", Result: "A\npassword=hidden", ToolID: "call-1", ToolTitle: "build", ToolStatus: "completed", ToolOutput: "Authorization: Bearer hidden"}
	u := SubagentUpdate(e, "API_KEY=hiddenvalue")
	c := u["subagent"].(map[string]any)
	if u["sessionUpdate"] != "subagent_update" || c["id"] != e.ID || c["version"] != 1 || c["name"] != e.Name || c["status"] != e.Status || c["runId"] != e.RunID || c["prompt"] != "public [redacted]" || c["toolTitle"] != "build" || c["toolStatus"] != "completed" {
		t.Fatalf("bad child update: %v", c)
	}
	if _, err := time.Parse(time.RFC3339Nano, c["updatedAt"].(string)); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(UpdateFrame("parent", u))
	if err != nil || strings.Contains(string(raw), "hidden") || !strings.Contains(string(raw), `"sessionId":"parent"`) || strings.Contains(string(raw), "tool_call") {
		t.Fatalf("bad parent envelope: %s %v", raw, err)
	}
}

func TestSubagentIdentityAndBounds(t *testing.T) {
	for _, id := range []string{"", "x\ny", " ", string([]byte{0xff}), strings.Repeat("z", 257)} {
		if SubagentUpdate(SubagentEvent{ID: id}) != nil || id != "" && SubagentUpdate(SubagentEvent{ID: "agent", RunID: id}) != nil {
			t.Errorf("accepted ambiguous identifier %q", id)
		}
	}
	u := SubagentUpdate(SubagentEvent{ID: "a", Status: "idle", ToolOutput: "unowned output", Result: strings.Repeat("文", 6000)})
	c := u["subagent"].(map[string]any)
	got := c["result"].(string)
	if c["status"] != nil || c["toolOutput"] != nil || len(got) > 16384+len("…") || !utf8.ValidString(got) || !strings.HasSuffix(got, "…") {
		t.Fatal("unexpected field projection")
	}
}
