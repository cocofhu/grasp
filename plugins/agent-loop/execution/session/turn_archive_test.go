package session

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/plugins/agent-loop/internal/acpchunk"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

func TestConversationEventLogFoldsNumberedLongTurn(t *testing.T) {
	// The Runner numbers only op:event. The fixture starts with queue_state.
	const turn = "long-turn"
	op := link.TurnOperation(turn)
	plain := longConversationTurn()[1:]
	input := make([]any, len(plain))
	for i, raw := range plain {
		plain[i] = bytes.Replace(raw, []byte(`"opId":"g1"`), []byte(`"opId":"`+op+`"`), 1)
		input[i] = plain[i]
	}
	live := numberedTurnFrames(t, input)
	saved := foldConversationFrames(live).Frames()
	reply := checkTurnArchive(t, turn, live, saved, 16)
	if len(live) != 12025 || !reflect.DeepEqual(reply, conversationReplyOf(plain)) || len(reply.Tools()) != 3 || len(reply.Steers()) != 1 {
		t.Fatalf("numbered turn differs: %d frames, tools=%v steers=%v", len(live), reply.Tools(), reply.Steers())
	}
}

// Marshal once so receipts and live WebSocket messages carry the same
// bytes as on the Runner. WriteJSON appends a newline to standalone frames.
func numberedTurnFrames(t *testing.T, input []any) []json.RawMessage {
	t.Helper()
	frames := make([]json.RawMessage, len(input))
	for i, event := range sandboxtest.TurnEvents(input...) {
		raw, err := json.Marshal(event)
		if err != nil {
			t.Error(err)
		}
		frames[i] = raw
	}
	return frames
}

// Compare every source position and the entire reply. Only plain text runs
// may lose their individual positions in the saved presentation.
func checkTurnArchive(t *testing.T, turn string, live, saved []json.RawMessage, wantFrames int) *gateway.Reply {
	t.Helper()
	if len(saved) != wantFrames {
		t.Fatalf("saved %d of %d frames, want %d", len(saved), len(live), wantFrames)
	}
	op := link.TurnOperation(turn)
	var boundaries []json.RawMessage
	for i, raw := range live {
		var f struct {
			Op, OpID string
			TurnSeq  int
			Data     struct {
				Type   string
				Update struct{ SessionUpdate string }
			}
		}
		if json.Unmarshal(raw, &f) != nil || f.Op != "event" || f.OpID != op || f.TurnSeq != i+1 {
			t.Fatalf("invalid source at %d: %s", i+1, raw)
		}
		if i == len(live)-1 && f.Data.Type != "prompt_done" {
			t.Fatalf("missing completion at %d", i+1)
		}
		switch f.Data.Update.SessionUpdate {
		case "agent_message_chunk", "agent_thought_chunk":
		default:
			boundaries = append(boundaries, raw)
		}
	}
	for _, raw := range saved {
		if _, _, text := acpchunk.Split(raw); text {
			continue
		}
		if len(boundaries) == 0 || !bytes.Equal(boundaries[0], raw) {
			t.Fatalf("changed or unexpected history event: %s", raw)
		}
		boundaries = boundaries[1:]
	}
	if len(boundaries) != 0 || !bytes.Equal(saved[len(saved)-1], live[len(live)-1]) {
		t.Fatalf("lost history events or final position %d", len(live))
	}
	got := conversationReplyOf(saved)
	if !reflect.DeepEqual(got, conversationReplyOf(live)) {
		t.Fatal("saved reply differs from the live timeline")
	}
	t.Logf("source=%d archive=%d tools=%d steers=%d", len(live), len(saved), len(got.Tools()), len(got.Steers()))
	return got
}

func childObservation(op string) map[string]any {
	return map[string]any{"op": "event", "opId": op, "data": map[string]any{
		"type": "session_update", "update": map[string]any{
			"sessionUpdate": "subagent_update", "subagent": map[string]any{
				"version": 1, "id": "child", "status": "completed", "result": "child answer",
				"toolId": "test", "toolTitle": "build", "toolStatus": "completed",
			},
		},
	}}
}

func TestSubagentArchiveKeepsParentLink(t *testing.T) {
	const turn = "subagent"
	op := link.TurnOperation(turn)
	live := numberedTurnFrames(t, []any{
		conversationChunk(op, "agent_message_chunk", "[guide](https://example."),
		childObservation(op),
		conversationChunk(op, "agent_message_chunk", "org/)"),
		map[string]any{"op": "event", "opId": op, "data": map[string]string{"type": "prompt_done", "stopReason": "end_turn"}},
	})
	saved := foldConversationFrames(live).Frames()
	reply := checkTurnArchive(t, turn, live, saved, 4)
	if reply.Text() != "[guide](https://example.org/)" || len(reply.Tools()) != 0 || !bytes.Contains(saved[1], []byte("child answer")) {
		t.Fatalf("parent=%q, saved=%s", reply.Text(), saved)
	}
}
