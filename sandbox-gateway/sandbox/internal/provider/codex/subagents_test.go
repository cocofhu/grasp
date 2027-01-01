package codex

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"backend/internal/provider"
)

func TestSubagentCollabTargetsUseTheirOwnOutcomes(t *testing.T) {
	rec := &recorder{}
	s := &session{threadID: "main", env: []string{"MODEL_API_KEY=maskedValue"}, onEvent: rec.add, subagents: map[string]bool{}, turn: &activeTurn{id: "turn"}}
	notify := func(method, parent, turn, item string) {
		t.Helper()
		if err := s.onNotification(json.RawMessage(`{"method":"` + method + `","params":{"threadId":"` + parent + `","turnId":"` + turn + `","item":` + item + `}}`)); err != nil {
			t.Fatal(err)
		}
	}
	const spawn = `{"type":"collabAgentToolCall","tool":"spawnAgent","id":"spawn","senderThreadId":"main","receiverThreadIds":["a","b","c"],"status":"completed","agentsStates":{"a":{"status":"pendingInit"},"b":{"status":"running"}},"prompt":"private","arguments":{"secret":"private"}}`
	notify("item/started", "main", "turn", spawn)
	notify("item/completed", "main", "turn", spawn)
	notify("item/completed", "main", "turn", `{"type":"collabAgentToolCall","tool":"wait","id":"wait","senderThreadId":"main","status":"completed","agentsStates":{"a":{"status":"completed","message":"answer maskedValue"},"b":{"status":"errored","message":"private"},"c":{"status":"interrupted"},"other":{"status":"completed","message":"private"}},"aggregatedOutput":"private"}`)
	notify("item/completed", "main", "old", spawn)
	notify("item/completed", "other", "turn", spawn)
	notify("item/completed", "main", "turn", `{"type":"collabAgentToolCall","id":"wrong","senderThreadId":"other","tool":"spawnAgent","receiverThreadIds":["x"]}`)
	notify("item/completed", "b", "child", `{"type":"agentMessage","text":"private"}`)
	notify("item/completed", "main", "turn", `{"type":"agentMessage","text":"parent"}`)
	got := rec.updates("subagent_update")
	if len(got) != 6 || len(s.subagents) != 0 || rec.text("agent_message_chunk") != "parent" {
		t.Fatalf("unexpected child routing: %v; waiting: %v", rec.snapshot(), s.subagents)
	}
	for i, update := range got {
		child := update["subagent"].(map[string]any)
		if child["id"] != []string{"a", "b", "c"}[i%3] || child["runId"] != "spawn" || child["status"] != []string{"running", "running", "running", "completed", "failed", "cancelled"}[i] {
			t.Fatalf("update %d: %v", i, child)
		}
	}
	if got[3]["subagent"].(map[string]any)["result"] != "answer [redacted]" {
		t.Fatalf("lost answer: %v", got)
	}
	raw, err := json.Marshal(rec.snapshot())
	if err != nil || strings.Contains(string(raw), "private") || strings.Contains(string(raw), "maskedValue") {
		t.Fatalf("private child data in %s: %v", raw, err)
	}
}

func TestSubagentActivityFollowupsReuseThreadNotRun(t *testing.T) {
	rec := &recorder{}
	s := &session{threadID: "main", onEvent: rec.add, subagents: map[string]bool{}, turn: &activeTurn{id: "turn"}}
	for _, step := range []struct{ kind, id string }{
		{"started", "1"}, {"started", "1"}, {"completed", "2"}, {"started", "1"}, {"interacted", "3"}, {"completed", "2"}, {"interrupted", "4"},
	} {
		s.childUpdates(s.turn, threadItem{ID: step.id, Type: "subAgentActivity", Kind: step.kind, AgentThreadID: "a", AgentPath: "/root/helper"})
	}
	got := rec.updates("subagent_update")
	if len(got) != 4 {
		t.Fatalf("unexpected updates: %v", got)
	}
	for i, update := range got {
		c := update["subagent"].(map[string]any)
		if c["id"] != "a" || c["runId"] != []string{"1", "1", "3", "3"}[i] || c["name"] != "helper" || c["status"] != []string{"running", "completed", "running", "cancelled"}[i] {
			t.Fatalf("update %d: %v", i, c)
		}
	}
}

func TestSubagentReadOnlyUsesPublicFinalMessageOfMatchingTurn(t *testing.T) {
	for _, tc := range []struct{ payload, status, result string }{
		{`not json`, "unknown", ""},
		{`{"data":[]}`, "unknown", ""},
		{`{"nextCursor":"older","data":[{"rootTurnId":"parent","status":"completed","items":[{"type":"agentMessage","text":"old"}]}]}`, "unknown", ""},
		{`{"data":[{"rootTurnId":"old","status":"completed","items":[{"type":"agentMessage","text":"other turn"}]}]}`, "unknown", ""},
		{`{"data":[{"rootTurnId":"parent","status":"failed","items":[{"type":"agentMessage","text":"partial"}]}]}`, "failed", ""},
		{`{"data":[{"rootTurnId":"parent","status":"completed","items":[{"type":"agentMessage","text":"hidden","moderation":{"display":{"mode":"hide"}}}]}]}`, "completed", ""},
		{`{"data":[{"rootTurnId":"parent","status":"completed","items":[{"type":"agentMessage","text":"ok","phase":"final_answer"},{"type":"agentMessage","phase":"commentary","text":"progress"},{"type":"reasoning","text":"private"}]}]}`, "completed", "ok"},
	} {
		event := provider.SubagentEvent{Status: "unknown"}
		(&activeTurn{id: "parent"}).readChildReply(json.RawMessage(tc.payload), &event)
		if event.Status != tc.status || event.Result != tc.result {
			t.Fatalf("reply for %s: %+v", tc.payload, event)
		}
	}
}

func TestParentTurnWaitsForActivitySnapshot(t *testing.T) {
	pollSubagents(t, 10*time.Millisecond)
	s, rec := open(t, provider.OpenOptions{})
	res, err := prompt(t, s, nil, "delegate")
	if err != nil || res.StopReason != "end_turn" {
		t.Fatalf("turn: %v %v", res, err)
	}
	got := rec.updates("subagent_update")
	if len(got) != 2 || got[0]["subagent"].(map[string]any)["status"] != "running" || got[1]["subagent"].(map[string]any)["result"] != "checked" {
		t.Fatalf("missing child result: %v", got)
	}
	frames := rec.snapshot()
	if frames[len(frames)-1]["type"] != "prompt_done" || rec.text("agent_message_chunk") != "" {
		t.Fatalf("child result out of order: %v", frames)
	}
}

func TestChildNamesRequireConfirmedParentAndActivity(t *testing.T) {
	rec := &recorder{}
	turn := &activeTurn{id: "turn"}
	s := &session{threadID: "main", turn: turn, onEvent: rec.add, subagents: map[string]bool{}}
	for _, raw := range []string{
		`{"method":"thread/started","params":{"thread":{"id":"a","parentThreadId":"main","agentNickname":"Scout","agentRole":"reader"}}}`,
		`{"method":"thread/started","params":{"thread":{"id":"b","parentThreadId":"other","agentNickname":"foreign"}}}`,
		`{"method":"item/completed","params":{"threadId":"main","turnId":"turn","item":{"id":"spawn","type":"collabAgentToolCall","tool":"spawnAgent","receiverThreadIds":["a","b"]}}}`,
		`{"method":"thread/started","params":{"thread":{"id":"b","parentThreadId":"main","agentRole":"tester"}}}`,
	} {
		if err := s.onNotification(json.RawMessage(raw)); err != nil {
			t.Fatal(err)
		}
	}
	s.finishChildren(t.Context(), turn, false)
	s.noteChildThread(childThread{ID: "c", ParentID: "main", Nickname: "late"})
	s.childUpdates(turn, threadItem{ID: "late", Type: "subAgentActivity", AgentThreadID: "c", Kind: "started"})
	got := rec.updates("subagent_update")
	if len(got) != 5 {
		t.Fatalf("unexpected child events %v", got)
	}
	child := func(i int) map[string]any { return got[i]["subagent"].(map[string]any) }
	if child(0)["name"] != "Scout" || child(1)["name"] != nil || child(2)["name"] != "tester" || child(3)["status"] != "unknown" || child(4)["status"] != "unknown" {
		t.Fatalf("names or end state: %v", got)
	}
}

func TestChildReplyMissingRootIsNeverImported(t *testing.T) {
	var event provider.SubagentEvent
	new(activeTurn).readChildReply(json.RawMessage(`{"data":[{"status":"completed","items":[{"type":"agentMessage","text":"other"}]}]}`), &event)
	if event.Result != "" || event.Status != "" {
		t.Fatalf("unattributed turn leaked: %+v", event)
	}
}

func TestChildStepsExcludeRawCommandsAndArguments(t *testing.T) {
	raw := json.RawMessage(`{"data":[{"rootTurnId":"current","status":"completed","items":[
		{"type":"commandExecution","id":"cmd","status":"completed","command":"private","aggregatedOutput":"private","exitCode":0},
		{"type":"mcpToolCall","id":"mcp","status":"failed","arguments":{"data":"private"}},
		{"type":"other","id":"unknown","text":"private"},
		{"type":"reasoning","id":"thought","text":"private"},
		{"type":"agentMessage","text":"answer"}
	]}]}`)
	event := provider.SubagentEvent{ID: "child", RunID: "run"}
	got, _ := (&activeTurn{id: "current"}).readChildReply(raw, &event)
	if len(got) != 2 || got[0].ToolID != "cmd" || got[0].RunID != "run" || got[0].ToolOutput != "exit=0" || got[1].ToolStatus != "failed" || event.Result != "answer" {
		t.Fatalf("child steps = %+v, result = %+v", got, event)
	}
	if b, err := json.Marshal(got); err != nil || strings.Contains(string(b), "private") {
		t.Fatalf("raw child details leaked: %s", b)
	}
}

func TestReusedChildDoesNotBorrowEarlierAnswer(t *testing.T) {
	pollSubagents(t, 10*time.Millisecond)
	s, rec := open(t, provider.OpenOptions{})
	res, err := prompt(t, s, nil, "delegate reused")
	if err != nil || res.StopReason != "end_turn" {
		t.Fatalf("turn: %v %v", res, err)
	}
	got := rec.updates("subagent_update")
	if len(got) != 4 {
		t.Fatalf("ambiguous child history: %v", got)
	}
	for i, update := range got {
		child := update["subagent"].(map[string]any)
		if child["runId"] != []string{"call_1", "call_1", "step-1", "step-1"}[i] ||
			child["status"] != []string{"running", "completed", "running", "completed"}[i] ||
			child["result"] != nil {
			t.Fatalf("wrong child run: %v", child)
		}
	}
}

func TestChildHistoryDoesNotOverrideTerminalState(t *testing.T) {
	ev := provider.SubagentEvent{Status: "completed"}
	(&activeTurn{id: "parent"}).readChildReply(json.RawMessage(`{"data":[{"rootTurnId":"parent","status":"failed"}]}`), &ev)
	if ev.Status != "completed" {
		t.Fatalf("status changed: %+v", ev)
	}
}

func TestUsageReplayDuringThreadBinding(t *testing.T) {
	// The fake sends a usage update immediately after each resume response.
	// Exercise the concurrent reader and openThread writer under -race.
	s, _ := open(t, provider.OpenOptions{ResumeSessionID: "resume-usage"})
	for range 100 {
		if err := s.openThread(t.Context(), "thread/resume", map[string]any{"threadId": "resume-usage"}); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.CumulativeUsage()) != 0 {
		t.Fatal("replayed usage attributed before a turn started")
	}
}

func TestChildUsageRequiresUnambiguousBaseline(t *testing.T) {
	ref := turnRef{ThreadID: "child", TurnID: "one"}
	first := usageSnapshot{Input: new(int64(100)), Output: new(int64(20))}
	last := usageSnapshot{Input: new(int64(150)), Output: new(int64(30))}
	total := usageSnapshot{Input: new(int64(250)), Output: new(int64(50))}
	read := func(turn *activeTurn) *provider.TokenUsage {
		event := provider.SubagentEvent{ID: ref.ThreadID, Status: "completed"}
		turn.readChildReply(json.RawMessage(`{"data":[{"id":"one","rootTurnId":"parent","status":"completed","items":[{"type":"agentMessage","text":"done"}]}]}`), &event)
		if event.Result != "done" {
			t.Fatalf("lost reply: %+v", event)
		}
		return event.Usage
	}
	missing := &activeTurn{id: "parent"}
	missing.observeChildUsage(ref, total, last)
	missing.observeChildUsage(ref, total, last)
	if got := read(missing); got != nil {
		t.Fatalf("last request mistaken for full turn: %+v", got)
	}
	complete := &activeTurn{id: "parent"}
	complete.observeChildUsage(ref, first, first)
	complete.observeChildUsage(ref, total, last)
	complete.observeChildUsage(ref, total, last)
	if got := read(complete); got == nil || *got != *total.counters() {
		t.Fatalf("full turn: %+v", got)
	}
	complete.observeChildUsage(ref, first, first)
	if got := read(complete); got != nil {
		t.Fatalf("regressed usage: %+v", got)
	}
}

func TestChildReportsSurviveSteeringAndSlowSibling(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	if err := os.Mkdir(filepath.Join(home, "sessions"), 0o700); err != nil {
		t.Fatal(err)
	}
	const zero = `{"type":"token_usage_record","payload":{"thread_id":"queue","turn_id":"queue-turn","root_turn_id":"turn-1","turn_token_usage":{"input_tokens":0,"output_tokens":0}}}
{"type":"event_msg","payload":{"type":"task_complete","turn_id":"queue-turn","root_turn_id":"turn-1"}}`
	if err := os.WriteFile(filepath.Join(home, "sessions", "queue.jsonl"), []byte(zero), 0o600); err != nil {
		t.Fatal(err)
	}
	s, rec := open(t, provider.OpenOptions{})
	result, err := prompt(t, s, nil, "parallel children")
	if err != nil || result.StopReason != "end_turn" || len(result.Usage) != 0 || len(s.CumulativeUsage()) != 0 {
		t.Fatalf("child affected parent: %+v %v", result, err)
	}
	rows := map[string]map[string]any{}
	for _, update := range rec.updates("subagent_update") {
		child := update["subagent"].(map[string]any)
		rows[child["id"].(string)] = child
	}
	prs := rows["prs"]
	if prs["result"] != "checked" || prs["runId"] != "prsstarted" || prs["backend"] != "codex" ||
		prs["durationMs"] != float64(9123) || prs["startedAt"] != "2023-11-14T22:13:20Z" || prs["endedAt"] != "2023-11-14T22:13:29Z" {
		t.Fatalf("missing report: %v", rows)
	}
	first := rec.updates("subagent_update")[0]["subagent"].(map[string]any)
	if first["modelId"] != "child-model" || first["reasoningEffort"] != "medium" {
		t.Fatalf("missing model: %v", first)
	}
	usage, ok := prs["usage"].(map[string]any)
	if !ok || usage["inputTokens"] != float64(104) || usage["cacheReadTokens"] != float64(24) || usage["outputTokens"] != float64(32) ||
		rows["a-slow"]["usage"] != nil || rows["queue"]["result"] != "checked" || rows["a-slow"]["result"] != nil {
		t.Fatalf("wrong child attribution: %v", rows)
	}
	measured, ok := rows["queue"]["usage"].(map[string]any)
	if !ok || measured["inputTokens"] != float64(0) || measured["outputTokens"] != float64(0) {
		t.Fatalf("lost measured zero: %v", rows["queue"])
	}
}

func TestChildRolloutRequiresCompletedMatchingTurn(t *testing.T) {
	home := t.TempDir()
	s := &session{threadID: "parent", env: []string{"CODEX_HOME=" + home}}
	dir := filepath.Join(home, "sessions")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "child.jsonl")
	const record = `{"type":"token_usage_record","payload":{"thread_id":"prs","turn_id":"t","root_turn_id":"root","usage":{"input_tokens":5},"turn_token_usage":{"input_tokens":128,"cached_input_tokens":24,"cache_write_input_tokens":4,"output_tokens":32,"reasoning_output_tokens":2},"thread_token_usage":{"input_tokens":9000}}}`
	const done = `{"type":"event_msg","payload":{"type":"task_complete","turn_id":"t","root_turn_id":"root"}}`
	write := func(contents string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{record, done + "\n" + record, strings.Replace(record, "128", "-1", 1) + "\n" + done,
		strings.Replace(record, "root\"", "other\"", 1) + "\n" + done} {
		write(bad)
		if u := s.childTurnUsage(path, "prs", "t", "root"); u != nil {
			t.Fatalf("unverified counters: %+v", u)
		}
	}
	write(strings.Repeat("x", 600<<10) + "\n" + record + "\n" + record + "\n" + done + "\n")
	if u := s.childTurnUsage(path, "prs", "t", "root"); u == nil || *u != (provider.TokenUsage{
		InputTokens: 100, CacheReadTokens: 24, CacheWriteTokens: 4, OutputTokens: 32,
	}) {
		t.Fatalf("wrong turn usage: %+v", u)
	}
	if s.childTurnUsage(path, "other", "t", "root") != nil || s.childTurnUsage(path, "prs", "old", "root") != nil ||
		s.childTurnUsage(path, "prs", "t", "old") != nil {
		t.Fatal("unrelated counters escaped")
	}
	outside := filepath.Join(home, "outside.jsonl")
	if err := os.Rename(path, outside); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, path); err != nil {
		t.Fatal(err)
	}
	if s.childTurnUsage(path, "prs", "t", "root") != nil || s.childTurnUsage(outside, "prs", "t", "root") != nil {
		t.Fatal("read outside session directory")
	}
}
