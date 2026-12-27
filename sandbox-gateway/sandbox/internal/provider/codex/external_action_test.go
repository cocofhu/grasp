package codex

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestExternalActionMCP(t *testing.T) {
	var frames []string
	s := &session{onEvent: func(raw json.RawMessage) { frames = append(frames, string(raw)) }}
	item := threadItem{ID: "id", Type: "mcpToolCall", Tool: "send_email", Status: "completed", Result: json.RawMessage(`{"isError":true,"content":[{"text":"rejected"}]}`)}
	s.itemStarted(item)
	s.itemCompleted(item, false)
	item.Tool = "read_email"
	s.itemStarted(item)
	s.itemCompleted(item, false)
	if len(frames) != 4 || !strings.Contains(frames[0], `"externalAction":"send"`) ||
		!strings.Contains(frames[1], `"status":"failed"`) || !strings.Contains(frames[1], `"rawOutput"`) ||
		strings.Contains(frames[2], "externalAction") || strings.Contains(frames[3], "rawOutput") {
		t.Fatalf("unexpected MCP frames %v", frames)
	}
}
