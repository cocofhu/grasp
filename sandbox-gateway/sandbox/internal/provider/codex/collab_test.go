package codex

import (
	"encoding/json"
	"testing"
)

func TestCollabReplaysCannotCompleteAFollowup(t *testing.T) {
	rec := &recorder{}
	s := &session{threadID: "p", onEvent: rec.add, turn: &activeTurn{id: "t"}, subagents: map[string]bool{}}
	send := func(phase, item string) {
		t.Helper()
		raw := json.RawMessage(`{"method":"item/` + phase + `","params":{"threadId":"p","turnId":"t","item":` + item + `}}`)
		if err := s.onNotification(raw); err != nil {
			t.Fatal(err)
		}
	}
	const first = `{"type":"collabAgentToolCall","tool":"wait","id":"wait1","agentsStates":{"kid":{"status":"completed","message":"FIRST"}}}`
	const followup = `{"type":"collabAgentToolCall","tool":"followupTask","id":"follow","receiverThreadIds":["kid"],"status":"completed","agentsStates":{"kid":{"status":"completed","message":"FIRST"}}}`
	send("completed", `{"type":"collabAgentToolCall","tool":"spawnAgent","id":"spawn","receiverThreadIds":["kid","other"],"status":"completed"}`)
	send("started", `{"type":"collabAgentToolCall","tool":"wait","id":"slow","receiverThreadIds":["kid","other"]}`)
	send("completed", first)
	send("started", `{"type":"collabAgentToolCall","tool":"sendInput","id":"failed","receiverThreadIds":["kid"],"status":"inProgress"}`)
	send("completed", `{"type":"collabAgentToolCall","tool":"sendInput","id":"failed","receiverThreadIds":["kid"],"status":"failed"}`)
	if s.subagents["kid"] {
		t.Fatal("failed dispatch woke the child")
	}
	send("completed", followup)
	send("completed", first)
	// The first completion of a delayed wait still belongs to the old
	// run for kid, but the sibling has not been reused.
	send("completed", `{"type":"collabAgentToolCall","tool":"wait","id":"slow","agentsStates":{"kid":{"status":"completed","message":"FIRST"},"other":{"status":"completed","message":"OTHER"}}}`)
	send("completed", `{"type":"collabAgentToolCall","tool":"sendInput","id":"steer","receiverThreadIds":["kid"],"status":"completed","agentsStates":{"kid":{"status":"completed","message":"FIRST"}}}`)
	send("started", `{"type":"collabAgentToolCall","tool":"wait","id":"wait2","receiverThreadIds":["kid"],"agentsStates":{"kid":{"status":"completed","message":"FIRST"}}}`)
	if !s.subagents["kid"] || s.subagents["other"] {
		t.Fatalf("wrong threads still pending: %v", s.subagents)
	}
	send("completed", `{"type":"collabAgentToolCall","tool":"wait","id":"wait2","agentsStates":{"kid":{"status":"completed","message":"SECOND"}}}`)
	send("started", followup)
	send("completed", followup)
	got := rec.updates("subagent_update")
	if len(got) != 6 || len(s.subagents) != 0 {
		t.Fatalf("unexpected child observations %v, waiting %v", got, s.subagents)
	}
	for i, want := range []struct{ run, status, result string }{
		{"spawn", "completed", "FIRST"}, {"follow", "running", ""},
		{"spawn", "completed", "OTHER"}, {"follow", "completed", "SECOND"},
	} {
		ev := got[i+2]["subagent"].(map[string]any)
		result, _ := ev["result"].(string)
		if ev["runId"] != want.run || ev["status"] != want.status || result != want.result {
			t.Fatalf("event %d = %v, want %+v", i+2, ev, want)
		}
	}
}

// Captured using codex-cli 0.177.4 with a local deterministic Responses endpoint.
// Thread IDs replaced and optional fields omitted. The sendInput
// acknowledgement carries the previous result, then wait carries the new one.
func TestSendInputReusesThreadAndWaitsForFreshResult(t *testing.T) {
	rec := &recorder{}
	s := &session{threadID: "p", onEvent: rec.add, turn: &activeTurn{id: "t"}, subagents: map[string]bool{}}
	items := []string{
		`{"method":"item/started","params":{"threadId":"p","turnId":"t","item":{"type":"collabAgentToolCall","id":"call_s1","tool":"spawnAgent","status":"inProgress","senderThreadId":"p","receiverThreadIds":[],"agentsStates":{}}}}`,
		`{"method":"item/completed","params":{"threadId":"p","turnId":"t","item":{"type":"collabAgentToolCall","id":"call_s1","tool":"spawnAgent","status":"completed","senderThreadId":"p","receiverThreadIds":["kid"],"agentsStates":{"kid":{"status":"pendingInit","message":null}}}}}`,
		`{"method":"item/started","params":{"threadId":"p","turnId":"t","item":{"type":"collabAgentToolCall","id":"call_w2","tool":"wait","status":"inProgress","senderThreadId":"p","receiverThreadIds":["kid"],"agentsStates":{}}}}`,
		`{"method":"item/completed","params":{"threadId":"p","turnId":"t","item":{"type":"collabAgentToolCall","id":"call_w2","tool":"wait","status":"completed","senderThreadId":"p","receiverThreadIds":["kid"],"agentsStates":{"kid":{"status":"completed","message":"CHILD_ANSWER_1"}}}}}`,
		`{"method":"item/started","params":{"threadId":"p","turnId":"t","item":{"type":"collabAgentToolCall","id":"call_f","tool":"sendInput","status":"inProgress","senderThreadId":"p","receiverThreadIds":["kid"],"agentsStates":{}}}}`,
		`{"method":"item/completed","params":{"threadId":"p","turnId":"t","item":{"type":"collabAgentToolCall","id":"call_f","tool":"sendInput","status":"completed","senderThreadId":"p","receiverThreadIds":["kid"],"agentsStates":{"kid":{"status":"completed","message":"CHILD_ANSWER_1"}}}}}`,
		`{"method":"item/started","params":{"threadId":"p","turnId":"t","item":{"type":"collabAgentToolCall","id":"call_w4","tool":"wait","status":"inProgress","senderThreadId":"p","receiverThreadIds":["kid"],"agentsStates":{}}}}`,
		`{"method":"item/completed","params":{"threadId":"p","turnId":"t","item":{"type":"collabAgentToolCall","id":"call_w4","tool":"wait","status":"completed","senderThreadId":"p","receiverThreadIds":["kid"],"agentsStates":{"kid":{"status":"completed","message":"CHILD_ANSWER_2"}}}}}`,
	}
	for _, raw := range items {
		if err := s.onNotification(json.RawMessage(raw)); err != nil {
			t.Fatal(err)
		}
	}
	got := rec.updates("subagent_update")
	if len(got) != 4 {
		t.Fatalf("want two complete runs, got %v", got)
	}
	for i, run := range []string{"call_s1", "call_f"} {
		start := got[2*i]["subagent"].(map[string]any)
		end := got[2*i+1]["subagent"].(map[string]any)
		answer := []string{"CHILD_ANSWER_1", "CHILD_ANSWER_2"}[i]
		if start["runId"] != run || start["status"] != "running" || end["runId"] != run || end["status"] != "completed" || end["result"] != answer {
			t.Fatalf("unexpected observations for %s: %v, %v", run, start, end)
		}
	}
}
