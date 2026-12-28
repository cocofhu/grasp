package pi

import (
	"encoding/json"
	"testing"
)

func TestMessageBoundaries(t *testing.T) {
	var ids []string
	s := &session{turn: &activeTurn{}, onEventFrame: func(raw json.RawMessage) {
		var frame struct{ Update struct{ MessageID string } }
		if err := json.Unmarshal(raw, &frame); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, frame.Update.MessageID)
	}}
	delta := json.RawMessage(`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"Hello"}}`)
	end := json.RawMessage(`{"type":"message_end","message":{"role":"assistant"}}`)
	s.onEvent(delta)
	s.onEvent(delta)
	s.onEvent(end)
	s.onEvent(delta)
	s.onEvent(end)
	if len(ids) != 3 || ids[0] == "" || ids[0] != ids[1] || ids[1] == ids[2] {
		t.Fatalf("message IDs %v", ids)
	}
}
