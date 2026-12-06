package services

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandbox"
)

func soloChunk(opID, kind, text string) json.RawMessage {
	b, _ := json.Marshal(map[string]any{"op": "event", "opId": opID, "data": map[string]any{
		"sessionId": "agent-1", "type": "session_update",
		"update": map[string]any{"sessionUpdate": kind, "content": map[string]any{"type": "text", "text": text}}}})
	return b
}

// longSoloTurn streams a turn the way a high-effort agent does: thousands of
// few-token chunks around tool calls, a steer and the turn's end.
func longSoloTurn() []json.RawMessage {
	var frames []json.RawMessage
	add := func(s string) { frames = append(frames, json.RawMessage(s)) }
	add(`{"op":"queue_state","busy":true}`)
	add(`{"op":"event","opId":"g1","data":{"type":"prompt_begin"}}`)
	for round := 0; round < 3; round++ {
		for i := 0; i < 4000; i++ {
			frames = append(frames, soloChunk("g1", "agent_thought_chunk", fmt.Sprintf("t%d ", i)))
		}
		for _, word := range []string{"Step ", "<", fmt.Sprint(round), "> & ", "done."} {
			frames = append(frames, soloChunk("g1", "agent_message_chunk", word))
		}
		add(fmt.Sprintf(`{"op":"event","opId":"g1","data":{"sessionId":"agent-1","type":"session_update","update":{"sessionUpdate":"tool_call","toolCallId":"c%d","title":"Shell","status":"in_progress","rawInput":{"command":"ls"}}}}`, round))
		add(fmt.Sprintf(`{"op":"event","opId":"g1","data":{"sessionId":"agent-1","type":"session_update","update":{"sessionUpdate":"tool_call_update","toolCallId":"c%d","status":"completed","rawOutput":"ok"}}}`, round))
		if round == 1 {
			add(`{"op":"event","opId":"g1","data":{"type":"user_steer","text":"also check the docs"}}`)
		}
	}
	frames = append(frames, soloChunk("g1", "agent_message_chunk", "Final answer."))
	add(`{"op":"event","opId":"g1","data":{"type":"prompt_done","stopReason":"end_turn"}}`)
	return frames
}

func foldSoloFrames(frames []json.RawMessage) *soloEventLog {
	var l soloEventLog
	for _, f := range frames {
		l.Add(f)
	}
	return &l
}

func soloReplyOf(frames []json.RawMessage) *sandbox.Reply {
	r := sandbox.NewReply(lang.EN)
	for _, f := range frames {
		r.Add(f)
	}
	return r
}

func TestSoloEventLogFoldsChunksWithoutChangingTheReply(t *testing.T) {
	raw := longSoloTurn()
	l := foldSoloFrames(raw)
	saved := l.Frames()
	if len(saved) > 30 {
		t.Fatalf("saved %d frames for %d streamed", len(saved), len(raw))
	}
	if text, frames := l.Truncated(); text != 0 || frames != 0 {
		t.Fatalf("truncated = %d bytes, %d frames", text, frames)
	}
	if got, want := sandbox.AggregateFrames(lang.EN, saved), sandbox.AggregateFrames(lang.EN, raw); !reflect.DeepEqual(got, want) {
		t.Fatalf("aggregate differs:\n got %+v\nwant %+v", got, want)
	}
	got, want := soloReplyOf(saved), soloReplyOf(raw)
	if got.Text() != want.Text() || !reflect.DeepEqual(got.Steers(), want.Steers()) || !reflect.DeepEqual(got.Tools(), want.Tools()) {
		t.Fatalf("reply differs: %q %v %v, want %q %v %v", got.Text(), got.Steers(), got.Tools(), want.Text(), want.Steers(), want.Tools())
	}
	if !strings.Contains(string(saved[len(saved)-2]), `"Final answer."`) || !strings.Contains(string(saved[len(saved)-1]), `"prompt_done"`) {
		t.Fatalf("turn end lost: %s %s", saved[len(saved)-2], saved[len(saved)-1])
	}
	if !strings.Contains(string(saved[3]), `Step <0> & done.`) {
		t.Fatalf("folded text should stay unescaped: %s", saved[3])
	}
}

func TestSoloEventLogBudgetKeepsStructure(t *testing.T) {
	text, frames := soloMaxEventText, soloMaxEventFrames
	soloMaxEventText, soloMaxEventFrames = 1000, 4
	t.Cleanup(func() { soloMaxEventText, soloMaxEventFrames = text, frames })

	l := foldSoloFrames(longSoloTurn())
	saved := l.Frames()
	droppedText, droppedFrames := l.Truncated()
	if droppedText == 0 || droppedFrames != 2 {
		t.Fatalf("truncated = %d bytes, %d frames", droppedText, droppedFrames)
	}
	reply := soloReplyOf(saved)
	if got := reply.Steers(); len(got) != 1 || got[0] != "also check the docs" {
		t.Fatalf("steer lost: %v", got)
	}
	if got := len(reply.Tools()); got != 2 {
		t.Fatalf("tools kept = %d, want the first 2 within the frame budget", got)
	}
	joined := string(saved[len(saved)-2]) + string(saved[len(saved)-1])
	if !strings.Contains(joined, `"prompt_done"`) || !strings.Contains(string(saved[len(saved)-1]), `"events_truncated"`) {
		t.Fatalf("saved tail = %s", joined)
	}
	var marker struct {
		Data struct {
			DroppedTextBytes int `json:"droppedTextBytes"`
			DroppedFrames    int `json:"droppedFrames"`
		} `json:"data"`
	}
	if err := json.Unmarshal(saved[len(saved)-1], &marker); err != nil || marker.Data.DroppedTextBytes != droppedText || marker.Data.DroppedFrames != 2 {
		t.Fatalf("marker = %s (%v)", saved[len(saved)-1], err)
	}
}

func TestSoloEventLogFoldsOnlyTheExactChunkShape(t *testing.T) {
	frames := []json.RawMessage{
		soloChunk("g1", "agent_message_chunk", "a"),
		soloChunk("g2", "agent_message_chunk", "b"),
		soloChunk("g2", "agent_thought_chunk", "c"),
		json.RawMessage(`{"op":"event","opId":"g2","data":{"sessionId":"agent-1","type":"session_update","update":{"sessionUpdate":"agent_thought_chunk","messageId":"m1","content":{"type":"text","text":"d"}}}}`),
		json.RawMessage(`{"op":"event","opId":"g2","data":{"sessionId":"agent-1","type":"session_update","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"image","text":"e"}}}}`),
		json.RawMessage(`{"op":"event","opId":"g2","data":{"sessionId":"agent-1","type":"session_update","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":7}}}}`),
		json.RawMessage(`{"op":"event","data":{"type":"session_update","update":"bad"}}`),
		json.RawMessage(`not json`),
		soloChunk("g2", "agent_thought_chunk", "f"),
		soloChunk("g2", "agent_thought_chunk", "g"),
	}
	l := foldSoloFrames(frames)
	saved := l.Frames()
	if len(saved) != len(frames)-1 {
		t.Fatalf("saved %d frames, want %d: %s", len(saved), len(frames)-1, saved)
	}
	if !strings.Contains(string(saved[len(saved)-1]), `"text":"fg"`) {
		t.Fatalf("last frame = %s", saved[len(saved)-1])
	}
	for i := 3; i < 8; i++ {
		if string(saved[i]) != string(frames[i]) {
			t.Fatalf("frame %d changed: %s", i, saved[i])
		}
	}
}

// streamChat plays frames through a turn's event callback.
type streamChat struct{ frames []json.RawMessage }

func (s streamChat) ChatWithTimeout(_ context.Context, _ uint, _ string, _ []models.PromptImage, _ time.Duration, _ *models.ChatExecution, onEvent func(json.RawMessage)) (*models.TokenUsage, models.TokenUsageByModel, error) {
	for _, f := range s.frames {
		onEvent(f)
	}
	return &models.TokenUsage{}, nil, nil
}

func (streamChat) Cancel(uint) {}

func TestSoloSavesTheWholeTimelineOfALongTurn(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	solo, _, _, _ := newSoloFixture(t, port, 3)
	raw := longSoloTurn()
	solo.SetChatterForTest(streamChat{frames: raw})
	view, err := solo.Create(context.Background(), "alice", SoloCreateInput{AgentName: "agentA", Text: "go"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = solo.Close(context.Background(), view.ID, "alice") }()
	var reply models.SoloMessage
	waitFor(t, "assistant reply", func() bool {
		msgs, _ := solo.Messages(view.ID, "alice")
		for _, m := range msgs {
			if m.Role == "assistant" {
				reply = m
				return true
			}
		}
		return false
	})
	if len(raw) <= 6000 || len(reply.Events) > 30 {
		t.Fatalf("saved %d frames for %d streamed", len(reply.Events), len(raw))
	}
	got, want := soloReplyOf(reply.Events), soloReplyOf(raw)
	if got.Text() != want.Text() || !strings.HasSuffix(got.Text(), "Final answer.") || !reflect.DeepEqual(got.Steers(), want.Steers()) || len(got.Tools()) != 3 {
		t.Fatalf("saved reply = %q %v %d tools", got.Text(), got.Steers(), len(got.Tools()))
	}
}

func TestSoloEventLogSnapshotIncludesTheOpenChunk(t *testing.T) {
	var l soloEventLog
	if !l.Empty() || l.Frames() != nil {
		t.Fatal("new log is not empty")
	}
	l.Add(soloChunk("g1", "agent_message_chunk", "Hel"))
	l.Add(soloChunk("g1", "agent_message_chunk", "lo"))
	first := l.Frames()
	if l.Empty() || len(first) != 1 || !strings.Contains(string(first[0]), `"text":"Hello"`) {
		t.Fatalf("snapshot = %s", first)
	}
	first[0][0] = 'x'
	l.Add(soloChunk("g1", "agent_message_chunk", "!"))
	if got := l.Frames(); len(got) != 1 || !strings.Contains(string(got[0]), `"text":"Hello!"`) {
		t.Fatalf("snapshot after more text = %s", got)
	}
}
