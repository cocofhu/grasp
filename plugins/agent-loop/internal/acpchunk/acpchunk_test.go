package acpchunk

import (
	"encoding/json"
	"testing"
)

func TestSplitJoinRoundTrip(t *testing.T) {
	raw := json.RawMessage(`{"op":"event","opId":"g1","data":{"sessionId":"agent-1","type":"session_update","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"a <b> & c"}}}}`)
	run, text, ok := Split(raw)
	if !ok || text != "a <b> & c" {
		t.Fatalf("split = %q %q %v", run, text, ok)
	}
	joined := Join(run, text)
	var a, b any
	if json.Unmarshal(raw, &a) != nil || json.Unmarshal(joined, &b) != nil {
		t.Fatalf("invalid JSON: %s", joined)
	}
	if ja, _ := json.Marshal(a); string(ja) != string(mustMarshal(b)) {
		t.Fatalf("join = %s, want %s", joined, raw)
	}
	if string(joined) != `{"data":{"sessionId":"agent-1","type":"session_update","update":{"content":{"text":"a <b> & c","type":"text"},"sessionUpdate":"agent_thought_chunk"}},"op":"event","opId":"g1"}` {
		t.Fatalf("join escapes or reorders text: %s", joined)
	}
	other, _, _ := Split(json.RawMessage(`{"op":"event","opId":"g1","data":{"sessionId":"agent-1","type":"session_update","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"x"}}}}`))
	if other == run {
		t.Fatal("thought and reply chunks share a run")
	}
	if (Folder{}).Join(run, "z") == nil {
		t.Fatal("folder join")
	}
	if r, _, ok := (Folder{}).Split(raw); !ok || r != run {
		t.Fatal("folder split")
	}
}

func mustMarshal(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func TestSplitOnlyPlainTextChunks(t *testing.T) {
	for _, raw := range []string{
		`not json`,
		`{"op":"queue_state","busy":true}`,
		`{"op":"event","opId":"g1","extra":1,"data":{"sessionId":"a","type":"session_update","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"x"}}}}`,
		`{"op":"event","opId":"g1","data":{"type":"prompt_done"}}`,
		`{"op":"event","opId":"g1","data":{"sessionId":"a","type":"session_update","update":"bad"}}`,
		`{"op":"event","opId":"g1","data":{"sessionId":"a","type":"session_update","update":{"sessionUpdate":"tool_call","content":{"type":"text","text":"x"}}}}`,
		`{"op":"event","opId":"g1","data":{"sessionId":"a","type":"session_update","update":{"sessionUpdate":"agent_thought_chunk","messageId":"m","content":{"type":"text","text":"x"}}}}`,
		`{"op":"event","opId":"g1","data":{"sessionId":"a","type":"session_update","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"image","text":"x"}}}}`,
		`{"op":"event","opId":"g1","data":{"sessionId":"a","type":"session_update","update":{"sessionUpdate":"agent_thought_chunk","content":"x"}}}`,
		`{"op":"event","opId":"g1","data":{"sessionId":"a","type":"session_update","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":7}}}}`,
		`{"op":"event","opId":7,"data":{"sessionId":"a","type":"session_update","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"x"}}}}`,
	} {
		if run, text, ok := Split(json.RawMessage(raw)); ok {
			t.Errorf("split(%s) = %q %q", raw, run, text)
		}
	}
}

func TestEventLogGroupsOnlyMatchingMessageIDs(t *testing.T) {
	var log EventLog
	for _, id := range []string{"m1", "m1", "m2"} {
		log.Add(json.RawMessage(`{"op":"event","opId":"g","data":{"sessionId":"s","type":"session_update","update":{"sessionUpdate":"agent_message_chunk","messageId":"` + id + `","content":{"type":"text","text":"x"}}}}`))
	}
	frames := log.Frames()
	if len(frames) != 2 {
		t.Fatalf("frames: %s", frames)
	}
	for i, want := range []string{"xx", "x"} {
		run, text, ok := Split(frames[i])
		var key []string
		if !ok || text != want || json.Unmarshal([]byte(run), &key) != nil || len(key) != 4 || key[3] != []string{"m1", "m2"}[i] {
			t.Fatalf("frame: %s", frames[i])
		}
	}
}
