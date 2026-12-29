package streamjson

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"backend/internal/provider"
	"backend/internal/provider/oneshot"
)

const agentUse = `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"task1","name":"Agent","input":{"description":"Check preview","subagent_type":"Explore","prompt":"PRIVATE instruction"}}]}}`

func TestClaudeSubagentTranscript(t *testing.T) {
	// Run through the real oneshot mapper, including parent result fallback.
	const wire = `{"type":"system","subtype":"init","session_id":"parent"}
` + agentUse + `
{"type":"assistant","session_id":"PRIVATE","parent_tool_use_id":"task1","message":{"usage":{"input_tokens":999},"content":[{"type":"thinking","thinking":"PRIVATE thought"},{"type":"text","text":"PRIVATE planning"},{"type":"tool_use","name":"Read","id":"read1","input":{"file_path":"PRIVATE"}}]}}
{"type":"user","parent_tool_use_id":"task1","message":{"content":[{"type":"tool_result","tool_use_id":"read1","content":"PRIVATE file","is_error":true}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"task1","content":"PRIVATE raw"}]},"tool_use_result":{"status":"completed","content":[{"type":"text","text":"Preview "},{"type":"thinking","text":"PRIVATE"},{ "type":"text","text":"works"}],"prompt":"PRIVATE"}}
{"type":"result","subtype":"success","result":"Parent answer"}`
	root := t.TempDir()
	binary := filepath.Join(root, "claude")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\ncat <<'END'\n"+wire+"\nEND\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var events []json.RawMessage
	ctx := context.Background()
	session, err := New(Config{AgentName: provider.ClaudeCode, Bin: binary}).Open(ctx, ctx, provider.OpenOptions{Cwd: root}, func(msg json.RawMessage) { events = append(events, msg) }, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	turn, err := session.Prompt(ctx, "check", nil)
	if err != nil || len(turn.Usage) != 0 || turn.StopReason != "end_turn" {
		t.Fatalf("turn=%+v err=%v", turn, err)
	}
	var children []map[string]any
	var text strings.Builder
	for _, raw := range events {
		if strings.Contains(string(raw), "PRIVATE") {
			t.Fatal("private data escaped the child")
		}
		var frame struct {
			SessionID string
			Update    struct {
				SessionUpdate string
				Content       struct{ Text string }
				Subagent      map[string]any
			}
		}
		if err := json.Unmarshal(raw, &frame); err != nil {
			t.Fatal(err)
		}
		switch frame.Update.SessionUpdate {
		case "subagent_update":
			if frame.SessionID != "parent" || frame.Update.Subagent["id"] != "task1" {
				t.Fatalf("wrong scope: %s", raw)
			}
			children = append(children, frame.Update.Subagent)
		case "agent_message_chunk":
			text.WriteString(frame.Update.Content.Text)
		case "":
		default:
			t.Fatalf("unexpected parent update %s", raw)
		}
	}
	if text.String() != "Parent answer" || len(children) != 4 {
		t.Fatalf("text=%q events=%v", text.String(), children)
	}
	if children[0]["name"] != "Explore" || children[0]["prompt"] != "Check preview" || children[0]["status"] != "running" || children[1]["toolTitle"] != "Read" || children[1]["toolId"] != "read1" || children[2]["toolStatus"] != "failed" || children[3]["status"] != "completed" || children[3]["result"] != "Preview works" {
		t.Fatalf("unexpected events %v", children)
	}
}

func TestClaudeTaskNotifications(t *testing.T) {
	for wire, want := range map[string]string{"completed": "completed", "stopped": "cancelled", "failed": "failed"} {
		parser := (&codec{c: Config{AgentName: provider.ClaudeCode}}).NewTurnParser(provider.OpenOptions{})
		parser.ParseLine([]byte(agentUse))
		for _, s := range []string{
			agentUse,
			`{"type":"system","subtype":"task_started","tool_use_id":"task1","task_id":"a1","run_id":"r1","task_type":"local_agent","is_backgrounded":true}`,
			`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"task1","content":"launch"}]},"tool_use_result":{"status":"async_launched","agentId":"a1"}}`,
			`{"type":"system","subtype":"task_notification","task_id":"a1","run_id":"old","status":"completed"}`,
			`{"type":"system","subtype":"task_notification","task_id":"a1","task_type":"local_bash","status":"completed"}`,
			`{"type":"system","subtype":"task_notification","task_id":"a1","ambient":true,"status":"completed"}`,
			`{"type":"system","subtype":"task_notification","task_id":"a1","status":"pending"}`,
			`{"type":"system","subtype":"task_notification","task_id":"unrelated","status":"completed"}`,
		} {
			if m := parser.ParseLine([]byte(s)).Msgs; len(m) != 0 {
				t.Fatalf("unexpected update %v for %s", m, s)
			}
		}
		done := []byte(`{"type":"system","subtype":"task_notification","task_id":"a1","run_id":"r1","status":"` + wire + `","summary":"Finished"}`)
		m := parser.ParseLine(done).Msgs
		if len(m) != 1 || m[0].Subagent == nil || m[0].Subagent.ID != "task1" || m[0].Subagent.Status != want || m[0].Subagent.Result != "Finished" {
			t.Fatalf("completion %v", m)
		}
		if len(parser.ParseLine(done).Msgs) != 0 {
			t.Error("terminal notice repeated")
		}
	}
}

func TestClaudeChildrenCannotMutateParent(t *testing.T) {
	c := &codec{c: Config{AgentName: provider.ClaudeCode}}
	p := c.NewTurnParser(provider.OpenOptions{})
	p.ParseLine([]byte(agentUse))
	for _, s := range []string{
		`{"type":"thinking","parent_tool_use_id":"task1","text":"hidden"}`,
		`{"type":"assistant","parent_tool_use_id":"other","session_id":"child","message":{"usage":{"input_tokens":4},"content":[{"type":"tool_use","name":"Bash","id":"hidden"}]}}`,
		`{"type":"user","isReplay":true,"parent_tool_use_id":"task1"}`,
		`{"type":"result","parent_tool_use_id":"task1","subtype":"success","result":"not the parent"}`,
	} {
		r := p.ParseLine([]byte(s))
		if r.SessionID != "" || r.StopReason != "" || r.UserMessagesConsumed != 0 || len(r.Msgs) > 0 || len(r.Usage) > 0 {
			t.Fatalf("child leaked to parent: %+v", r)
		}
	}
	if m := p.ParseLine([]byte(`{"type":"assistant","parent_tool_use_id":null,"message":{"content":[{"type":"text","text":"parent"}]}}`)).Msgs; len(m) != 1 || m[0].Text != "parent" {
		t.Fatal("dropped parent text")
	}
	other := c.NewTurnParser(provider.OpenOptions{})
	if m := other.ParseLine([]byte(`{"type":"assistant","parent_tool_use_id":"task1","message":{"content":[{"type":"tool_use","name":"Read","id":"tool"}]}}`)).Msgs; len(m) > 0 {
		t.Fatal("another parser inherited the task")
	}
	buddy := (&codec{c: Config{AgentName: provider.CodeBuddy}}).NewTurnParser(provider.OpenOptions{})
	if m := buddy.ParseLine([]byte(agentUse)).Msgs; len(m) != 1 || m[0].Kind != oneshot.KindToolUse {
		t.Fatal("assumed a different provider's protocol")
	}
}

func TestClaudeTaskRequiresEvidence(t *testing.T) {
	p := (&codec{c: Config{AgentName: provider.ClaudeCode}}).NewTurnParser(provider.OpenOptions{})
	m := p.ParseLine([]byte(`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Task","id":"u","input":{"prompt":"private"}}]}}`)).Msgs
	if len(m) != 1 || m[0].Kind != oneshot.KindToolUse || m[0].RawInput != nil {
		t.Fatalf("unverified call: %+v", m)
	}
	m = p.ParseLine([]byte(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"u","is_error":true,"content":"private receipt"}]}}`)).Msgs
	if len(m) != 1 || m[0].Kind != oneshot.KindToolResult || m[0].Text != "" || m[0].ToolStatus != "failed" {
		t.Fatal("unverified result exposed metadata")
	}
	p.ParseLine([]byte(agentUse))
	m = p.ParseLine([]byte(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"task1","content":"queued, not an answer"}]}}`)).Msgs
	if len(m) != 1 || m[0].Subagent.Status != "unknown" || m[0].Subagent.Result != "" {
		t.Fatal("guessed a terminal result")
	}
	m = p.ParseLine([]byte(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"task1","is_error":true,"content":"private"}]}}`)).Msgs
	if len(m) != 1 || m[0].Subagent.Status != "failed" || m[0].Subagent.Result != "" {
		t.Fatal("missing failure")
	}
}

func TestClaudeForegroundReportAfterNotification(t *testing.T) {
	p := (&codec{c: Config{AgentName: provider.ClaudeCode}}).NewTurnParser(provider.OpenOptions{})
	p.ParseLine([]byte(agentUse))
	p.ParseLine([]byte(`{"type":"system","subtype":"task_started","task_type":"local_agent","task_id":"a1","tool_use_id":"task1","run_id":"r1","is_backgrounded":false}`))
	done := p.ParseLine([]byte(`{"type":"system","subtype":"task_notification","task_id":"a1","tool_use_id":"task1","run_id":"r1","status":"completed","summary":"Preview works"}`))
	if len(done.Msgs) != 1 || done.Msgs[0].Subagent.Result != "Preview works" {
		t.Fatalf("missing report %v", done.Msgs)
	}
	report := `{"type":"user","parent_tool_use_id":null,"message":{"content":[{"type":"tool_result","tool_use_id":"task1","content":"internal metadata"}]},"tool_use_result":{"status":"completed","agentId":"a1","content":[{"type":"text","text":"Preview works"}]}}`
	if m := p.ParseLine([]byte(report)).Msgs; len(m) != 0 {
		t.Fatalf("duplicate report %v", m)
	}
	full := strings.Replace(report, "Preview works", "Preview works on mobile", 1)
	if m := p.ParseLine([]byte(full)).Msgs; len(m) != 1 || m[0].Subagent.Result != "Preview works on mobile" {
		t.Fatalf("missing full report %v", m)
	}
}

func TestClaudeSubagentRejectsMismatchedOrDetachedFrames(t *testing.T) {
	p := (&codec{c: Config{AgentName: provider.ClaudeCode}}).NewTurnParser(provider.OpenOptions{})
	p.ParseLine([]byte(agentUse))
	p.ParseLine([]byte(`{"type":"system","subtype":"task_started","task_type":"local_agent","task_id":"a1","tool_use_id":"task1","run_id":"r1"}`))
	for _, line := range []string{
		`{"type":"assistant","parent_tool_use_id":"task1","agent_id":"a2","message":{"content":[{"type":"tool_use","name":"Read","id":"read1"}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"task1","content":"private"}]},"tool_use_result":{"status":"completed","agentId":"a2","content":[{"type":"text","text":"unrelated"}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"other","content":"private"}]},"tool_use_result":{"status":"async_launched","agentId":"a2"}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"other","content":"private"}]},"tool_use_result":{"status":"remote_launched","taskId":"remote"}}`,
	} {
		if m := p.ParseLine([]byte(line)).Msgs; len(m) != 0 {
			t.Fatalf("leaked %+v", m)
		}
	}
}

func TestEmptyParentKeepsOrdinaryTranscript(t *testing.T) {
	p := (&codec{c: Config{AgentName: provider.CodeBuddy}}).NewTurnParser(provider.OpenOptions{})
	m := p.ParseLine([]byte(`{"type":"assistant","parent_tool_use_id":"","message":{"content":[{"type":"text","text":"parent"}]}}`)).Msgs
	if len(m) != 1 || m[0].Text != "parent" {
		t.Fatal("dropped ordinary assistant output")
	}
	done := p.ParseLine([]byte(`{"type":"result","parent_tool_use_id":"","subtype":"success","result":"parent"}`))
	if done.StopReason != "end_turn" || len(done.Msgs) != 0 {
		t.Fatal("dropped result or repeated the answer")
	}
}
