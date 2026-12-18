package app

import (
	"strings"
	"testing"
)

func TestNestedToolArgumentsAndInvalidAuditRecords(t *testing.T) {
	var tree any = map[string]any{"text": "must remain unreachable"}
	for range 16 {
		tree = []any{tree}
	}
	root := MaskAuditPayload(map[string]any{"arguments": tree})
	for item := root["arguments"]; ; {
		children, ok := item.([]any)
		if !ok {
			if item != "[max-depth]" {
				t.Fatalf("unbounded nested argument: %#v", item)
			}
			break
		}
		item = children[0]
	}
	broken := MaskAuditPayload(map[string]any{"tool": make(chan string), "token": "secret"})
	if len(broken) != 1 || broken["_error"] == nil {
		t.Fatalf("malformed tool payload leaked: %#v", broken)
	}
}

func TestAuditUsesOnlyNonEmptyTextForSessionIdentity(t *testing.T) {
	m := map[string]any{"runId": 77, "run_id": " ", "RunID": " chat ", "nodeId": false}
	session, scope := elevateRunNode("", "", "tool", "unused", m)
	if session != "chat" || scope != "" {
		t.Fatalf("metadata: %q/%q", session, scope)
	}
	large := map[string]any{}
	for _, name := range []string{"one", "two", "three", "four", "five"} {
		large[name] = strings.Repeat("x", 4000)
	}
	large["mcpSummary"] = map[string]any{"a": large["one"], "b": large["two"]}
	masked := MaskAuditPayload(large)
	if masked["_truncated"] != true || masked["mcpSummary"] != nil {
		t.Fatalf("oversized MCP summary was copied")
	}
}
