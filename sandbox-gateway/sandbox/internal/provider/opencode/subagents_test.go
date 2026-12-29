package opencode

import (
	"encoding/json"
	"strings"
	"testing"

	"backend/internal/provider"
)

// All events below arrive over one multiplexed stream, including replays,
// child user prompts, and unrelated or mislabelled session events.
func TestSubagentObservationsShareOnlyPublicAssistantResults(t *testing.T) {
	rec := &recorder{}
	s := newSession(nil, provider.OpenOptions{}, []string{"MODEL_API_KEY=maskedValue"}, rec.add, nil)
	s.id = "main"
	s.turn = &activeTurn{since: 100}
	for _, line := range []string{
		`{"type":"session.created","properties":{"info":{"id":"foreign","parentID":"other"}}}`,
		`{"type":"session.created","properties":{"info":{"id":"stale","parentID":"main","time":{"created":50}}}}`,
		`{"type":"session.created","properties":{"info":{"id":"child","parentID":"main","title":"Search","time":{"created":101}}}}`,
		`{"type":"session.created","properties":{"info":{"id":"child","parentID":"main","title":"replay"}}}`,
		`{"type":"session.status","properties":{"sessionID":"child","status":{"type":"busy"}}}`,
		`{"type":"message.updated","properties":{"sessionID":"child","info":{"role":"user","id":"q"}}}`,
		`{"type":"message.part.updated","properties":{"sessionID":"child","part":{"type":"text","id":"p0","messageID":"q","text":"private"}}}`,
		`{"type":"message.updated","properties":{"sessionID":"child","info":{"role":"assistant","parentID":"q","id":"reply","time":{"created":110}}}}`,
		`{"type":"message.part.updated","properties":{"sessionID":"main","part":{"sessionID":"child","type":"text","id":"collision","messageID":"reply","text":"private"}}}`,
		`{"type":"message.part.updated","properties":{"sessionID":"foreign","part":{"type":"text","id":"p1","messageID":"reply","text":"private"}}}`,
		`{"type":"message.part.updated","properties":{"sessionID":"child","part":{"type":"reasoning","id":"p1","messageID":"reply","text":"private"}}}`,
		`{"type":"message.part.delta","properties":{"sessionID":"child","field":"text","partID":"p1","messageID":"reply","delta":"private"}}`,
		`{"type":"message.part.updated","properties":{"sessionID":"child","part":{"type":"text","id":"p2","messageID":"reply","text":"private","synthetic":true}}}`,
		`{"type":"message.part.updated","properties":{"sessionID":"child","part":{"type":"tool","messageID":"reply","tool":"bash","callID":"tool","state":{"input":{"command":"private"},"status":"running"}}}}`,
		`{"type":"message.part.updated","properties":{"sessionID":"child","part":{"type":"tool","messageID":"reply","tool":"bash","callID":"tool","state":{"output":"private","status":"completed","metadata":{"exit":0}}}}}`,
		`{"type":"message.part.updated","properties":{"sessionID":"child","part":{"type":"text","id":"p3","messageID":"reply","text":"answer maskedValue"}}}`,
		`{"type":"message.updated","properties":{"sessionID":"child","info":{"role":"assistant","id":"reply","parentID":"q","time":{"created":110,"completed":112},"finish":"stop"}}}`,
		`{"type":"session.idle","properties":{"sessionID":"child"}}`,
		`{"type":"session.status","properties":{"sessionID":"child","status":{"type":"busy"}}}`,
		`{"type":"message.updated","properties":{"sessionID":"child","info":{"role":"assistant","parentID":"q","id":"replay","time":{"created":117}}}}`,
		`{"type":"message.part.updated","properties":{"sessionID":"child","part":{"type":"text","messageID":"replay","text":"private"}}}`,
	} {
		s.onEvent(json.RawMessage(line))
	}
	if len(s.parts) != 0 || len(s.roles) != 0 || len(s.unstarted) != 0 || len(s.openTools) != 0 || s.turn.settled || s.turn.errText != "" {
		t.Fatalf("child affected the parent: %+v", s.turn)
	}
	updates := rec.updates("subagent_update")
	if len(updates) != 4 || len(rec.snapshot()) != 4 {
		t.Fatalf("unexpected child stream: %v", rec.snapshot())
	}
	child := func(n int) map[string]any { return updates[n]["subagent"].(map[string]any) }
	if child(0)["name"] != "Search" || child(0)["status"] != "running" || child(1)["toolTitle"] != "bash" || child(2)["toolOutput"] != "exit=0" || child(3)["result"] != "answer [redacted]" || child(3)["status"] != "completed" {
		t.Fatalf("unexpected child details: %v", updates)
	}
	raw, err := json.Marshal(rec.snapshot())
	if err != nil || strings.Contains(string(raw), "private") || strings.Contains(string(raw), "maskedValue") {
		t.Fatalf("private data in %s: %v", raw, err)
	}
}

func TestChildTerminalStateIsExplicitAndScopedToOneTurn(t *testing.T) {
	rec := &recorder{}
	s := newSession(nil, provider.OpenOptions{}, nil, rec.add, nil)
	s.id = "main"
	s.turn = &activeTurn{since: 10}
	for _, id := range []string{"aborted", "failed", "idle", "deleted", "active"} {
		s.childCreated(id, "", 11)
	}
	s.onEvent(json.RawMessage(`{"type":"session.error","properties":{"sessionID":"aborted","error":{"name":"MessageAbortedError"}}}`))
	s.onEvent(json.RawMessage(`{"type":"message.updated","properties":{"sessionID":"failed","info":{"role":"assistant","id":"reply","error":{"name":"BadRequest"}}}}`))
	s.onEvent(json.RawMessage(`{"type":"session.idle","properties":{"sessionID":"idle"}}`))
	s.onEvent(json.RawMessage(`{"type":"session.deleted","properties":{"info":{"id":"deleted"}}}`))
	if s.turn.aborted || s.turn.errText != "" {
		t.Fatalf("child error reached parent %+v", s.turn)
	}
	s.endTurn()
	s.turn = &activeTurn{since: 20}
	s.childStatus("idle", "busy")
	s.childCreated("active", "", 11)
	s.childCreated("active", "", 0)
	s.onEvent(json.RawMessage(`{"type":"message.updated","properties":{"sessionID":"active","info":{"role":"assistant","id":"old","finish":"stop","time":{"completed":13}}}}`))
	got := rec.updates("subagent_update")
	if len(got) != 10 || len(s.turn.children) != 0 {
		t.Fatalf("child carried into next turn: %v", got)
	}
	for i, status := range []string{"cancelled", "failed", "unknown", "unknown", "unknown"} {
		if child := got[i+5]["subagent"].(map[string]any); child["status"] != status {
			t.Fatalf("child %d = %v, want %s", i, child, status)
		}
	}
}

func TestOpenCodeFollowupRequiresNewParentAndFreshMessage(t *testing.T) {
	rec := &recorder{}
	s := newSession(nil, provider.OpenOptions{}, nil, rec.add, nil)
	s.id = "main"
	s.turn = &activeTurn{since: 100}
	s.childCreated("child", "reader", 101)
	for _, raw := range []string{
		`{"type":"message.updated","properties":{"info":{"sessionID":"child","id":"first","role":"assistant","parentID":"u1","finish":"stop","time":{"created":102,"completed":120}}}}`,
		`{"type":"message.updated","properties":{"info":{"sessionID":"child","id":"old","role":"assistant","parentID":"u0","time":{"created":101}}}}`,
		`{"type":"message.updated","properties":{"info":{"sessionID":"child","id":"next","role":"assistant","parentID":"u2","time":{"created":130}}}}`,
		`{"type":"message.part.updated","properties":{"part":{"sessionID":"child","messageID":"next","type":"text","id":"p1","text":"new answer"}}}`,
		`{"type":"message.part.updated","properties":{"part":{"sessionID":"child","messageID":"first","type":"text","text":"old answer"}}}`,
		`{"type":"message.updated","properties":{"info":{"sessionID":"child","id":"next","role":"assistant","parentID":"u2","time":{"created":130,"completed":145},"finish":"stop"}}}`,
	} {
		s.onEvent(json.RawMessage(raw))
	}
	events := rec.updates("subagent_update")
	if len(events) != 4 {
		t.Fatalf("events: %v", events)
	}
	for _, update := range events[2:] {
		event := update["subagent"].(map[string]any)
		if event["runId"] != "u2" || event["name"] != "reader" {
			t.Fatalf("lost name or run: %v", event)
		}
	}
	if events[3]["subagent"].(map[string]any)["result"] != "new answer" {
		t.Fatalf("stale result: %v", events)
	}
}

func TestOpenCodeChildDeliveryPrecedesTurnEnd(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})
	rec := &recorder{}
	s := newSession(nil, provider.OpenOptions{}, nil, func(raw json.RawMessage) {
		if strings.Contains(string(raw), "running") {
			close(started)
			<-release
		}
		rec.add(raw)
	}, nil)
	s.id = "main"
	s.turn = &activeTurn{}
	go s.childCreated("child", "", 11)
	<-started
	go func() { s.endTurn(); close(done) }()
	close(release)
	<-done
	got := rec.updates("subagent_update")
	if len(got) != 2 || got[0]["subagent"].(map[string]any)["status"] != "running" || got[1]["subagent"].(map[string]any)["status"] != "unknown" {
		t.Fatalf("out of order: %v", got)
	}
}

func TestChildResultCombinesPartsOnceAndRejectsStaleUpdates(t *testing.T) {
	rec := &recorder{}
	s := newSession(nil, provider.OpenOptions{}, []string{"MODEL_API_KEY=maskedValue"}, rec.add, nil)
	s.id = "main"
	s.turn = &activeTurn{since: 100}
	s.childCreated("child", "reader", 101)
	s.onEvent(json.RawMessage(`{"type":"message.updated","properties":{"info":{"sessionID":"child","id":"reply","role":"assistant","parentID":"u1","time":{"created":102}}}}`))
	for _, p := range []part{
		{ID: "one", Text: "A"}, {ID: "one", Text: "A masked"}, {ID: "two", Text: "Value B"},
		{ID: "two", Text: "Value B"}, {ID: "one", Text: "A"}, {ID: "one", Text: "stale"},
	} {
		p.Type, p.MessageID = "text", "reply"
		s.childEvent("child", func(c *childSession) provider.SubagentEvent { return c.part(p) })
	}
	for range 2 {
		s.onEvent(json.RawMessage(`{"type":"message.updated","properties":{"info":{"sessionID":"child","id":"reply","role":"assistant","parentID":"u1","finish":"stop","time":{"created":102,"completed":110}}}}`))
		s.onEvent(json.RawMessage(`{"type":"message.part.updated","properties":{"part":{"sessionID":"child","messageID":"reply","id":"one","type":"text","text":"A"}}}`))
	}
	got := rec.updates("subagent_update")
	if len(got) != 2 || got[1]["subagent"].(map[string]any)["result"] != "A [redacted] B" {
		t.Fatalf("part snapshots were duplicated or lost: %v", got)
	}
}

func TestChildResultScopeAndBound(t *testing.T) {
	c := childSession{assistantID: "first", status: "running"}
	c.part(part{Type: "text", MessageID: "first", ID: "1", Text: "intermediate"})
	c.message(messageInfo{ID: "next", Role: "assistant"})
	c.part(part{Type: "text", MessageID: "next", ID: "2", Text: strings.Repeat("x", maxChildReplyBytes)})
	c.part(part{Type: "text", MessageID: "next", ID: "3", Text: "overflow"})
	c.part(part{Type: "text", MessageID: "next", ID: "4", Text: "trailer"})
	if !c.reply.overflow || c.reply.parts != nil {
		t.Fatalf("oversized snapshot was retained")
	}
}

func TestUnlinkedTaskStillHasPublicTitleAndOutcome(t *testing.T) {
	rec := &recorder{}
	s := newSession(nil, provider.OpenOptions{}, nil, rec.add, nil)
	s.id = "main"
	s.turn = &activeTurn{}
	s.onEvent(json.RawMessage(`{"type":"message.part.updated","properties":{"part":{"sessionID":"main","messageID":"m","id":"p","type":"tool","tool":"task","callID":"call","state":{"status":"completed","input":{"prompt":"private"},"output":"private"}}}}`))
	start, end := rec.updates("tool_call"), rec.updates("tool_call_update")
	if len(start) != 1 || len(end) != 1 || start[0]["title"] != "task" || end[0]["status"] != "completed" || len(rec.snapshot()) != 2 {
		t.Fatalf("unlinked task lost: %v", rec.snapshot())
	}
	if raw, err := json.Marshal(rec.snapshot()); err != nil || strings.Contains(string(raw), "private") {
		t.Fatalf("raw task leaked: %s", raw)
	}
}

func TestOpenCodeFollowupAfterIdleWithoutFinalMessage(t *testing.T) {
	rec := &recorder{}
	s := newSession(nil, provider.OpenOptions{}, nil, rec.add, nil)
	s.id = "main"
	s.turn = &activeTurn{since: 100}
	for _, line := range []string{
		`{"type":"session.created","properties":{"info":{"id":"kid","parentID":"main","title":"Inspect","time":{"created":101}}}}`,
		`{"type":"message.updated","properties":{"info":{"sessionID":"kid","id":"a1","role":"assistant","parentID":"u1","time":{"created":102}}}}`,
		`{"type":"message.part.updated","properties":{"part":{"sessionID":"kid","messageID":"a1","type":"tool","callID":"oldtool","tool":"bash","state":{"status":"completed","metadata":{"exit":0}}}}}`,
		`{"type":"session.idle","properties":{"sessionID":"kid"}}`,
		`{"type":"session.status","properties":{"sessionID":"kid","status":{"type":"busy"}}}`,
		`{"type":"message.updated","properties":{"info":{"sessionID":"kid","id":"a1","role":"assistant","parentID":"u1","time":{"created":102}}}}`,
		`{"type":"message.updated","properties":{"info":{"sessionID":"kid","id":"a1","role":"assistant","parentID":"u1","finish":"tool-calls","time":{"created":102,"completed":104}}}}`,
		`{"type":"message.updated","properties":{"info":{"sessionID":"kid","id":"stale","role":"assistant","parentID":"stale","time":{"created":102}}}}`,
		`{"type":"message.updated","properties":{"info":{"sessionID":"kid","id":"a2","role":"assistant","parentID":"u2","time":{"created":130}}}}`,
		`{"type":"message.part.updated","properties":{"part":{"sessionID":"kid","messageID":"a2","type":"text","id":"p2","text":"second answer"}}}`,
		`{"type":"message.updated","properties":{"info":{"sessionID":"kid","id":"a2","role":"assistant","parentID":"u2","time":{"created":130,"completed":140},"finish":"stop"}}}`,
	} {
		s.onEvent(json.RawMessage(line))
	}
	got := rec.updates("subagent_update")
	if len(got) != 5 {
		t.Fatalf("expected the first task to stay idle until the next prompt: %v", got)
	}
	event := func(i int) map[string]any { return got[i]["subagent"].(map[string]any) }
	if event(1)["toolId"] != "oldtool" || event(2)["status"] != "unknown" || event(2)["runId"] != nil ||
		event(3)["runId"] != "u2" || event(3)["status"] != "running" || event(4)["runId"] != "u2" || event(4)["result"] != "second answer" {
		t.Fatalf("unexpected follow-up after idle: %v", got)
	}
}

func TestChildIdleAllowsLateResultAndMoreStepsForSamePrompt(t *testing.T) {
	for _, next := range []string{"a1", "a2"} {
		c := childSession{parentID: "u1", assistantID: "a1", status: "unknown", created: 102}
		m := messageInfo{ID: next, ParentID: "u1", Role: "assistant"}
		m.Time.Created = 102
		if next != c.assistantID {
			m.Time.Created++
			if got := c.message(m); got.Status != "running" {
				t.Fatalf("new step did not resume the task: %+v", got)
			}
		}
		c.reply.observe("p1", "answer")
		m.Finish, m.Time.Completed = "stop", 104
		if got := c.message(m); got.Status != "completed" || got.Result != "answer" || c.runID != "" {
			t.Fatalf("lost late result of %s: %+v, run %q", next, got, c.runID)
		}
	}
}
