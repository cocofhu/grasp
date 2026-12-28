package session

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/agent-loop/internal/acpchunk"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
)

func conversationChunk(opID, kind, text string) json.RawMessage {
	b, _ := json.Marshal(map[string]any{"op": "event", "opId": opID, "data": map[string]any{
		"sessionId": "agent-1", "type": "session_update",
		"update": map[string]any{"sessionUpdate": kind, "content": map[string]any{"type": "text", "text": text}}}})
	return b
}

// longConversationTurn streams a turn the way a high-effort agent does: thousands of
// few-token chunks around tool calls, a steer and the turn's end.
func longConversationTurn() []json.RawMessage {
	var frames []json.RawMessage
	add := func(s string) { frames = append(frames, json.RawMessage(s)) }
	add(`{"op":"queue_state","busy":true}`)
	add(`{"op":"event","opId":"g1","data":{"type":"prompt_begin"}}`)
	for round := range 3 {
		for i := range 4000 {
			frames = append(frames, conversationChunk("g1", "agent_thought_chunk", fmt.Sprintf("t%d ", i)))
		}
		for _, word := range []string{"Step ", "<", fmt.Sprint(round), "> & ", "done."} {
			frames = append(frames, conversationChunk("g1", "agent_message_chunk", word))
		}
		add(fmt.Sprintf(`{"op":"event","opId":"g1","data":{"sessionId":"agent-1","type":"session_update","update":{"sessionUpdate":"tool_call","toolCallId":"c%d","title":"Shell","status":"in_progress","rawInput":{"command":"ls"}}}}`, round))
		add(fmt.Sprintf(`{"op":"event","opId":"g1","data":{"sessionId":"agent-1","type":"session_update","update":{"sessionUpdate":"tool_call_update","toolCallId":"c%d","status":"completed","rawOutput":"ok"}}}`, round))
		if round == 1 {
			add(`{"op":"event","opId":"g1","data":{"type":"user_steer","text":"also check the docs"}}`)
		}
	}
	frames = append(frames, conversationChunk("g1", "agent_message_chunk", "Final answer."))
	add(`{"op":"event","opId":"g1","data":{"type":"prompt_done","stopReason":"end_turn"}}`)
	return frames
}

func foldConversationFrames(frames []json.RawMessage) *acpchunk.EventLog {
	var l acpchunk.EventLog
	for _, f := range frames {
		l.Add(f)
	}
	return &l
}

func conversationReplyOf(frames []json.RawMessage) *gateway.Reply {
	r := gateway.NewReply()
	for _, f := range frames {
		r.Add(f)
	}
	return r
}

func TestConversationEventLogFoldsChunksWithoutChangingTheReply(t *testing.T) {
	raw := longConversationTurn()
	l := foldConversationFrames(raw)
	saved := l.Frames()
	if len(saved) > 30 {
		t.Fatalf("saved %d frames for %d streamed", len(saved), len(raw))
	}
	got, want := conversationReplyOf(saved), conversationReplyOf(raw)
	// Compare the entire production accumulator, including the timeline,
	// tool bodies and steer metadata hidden by the text projection.
	if !reflect.DeepEqual(got, want) {
		t.Fatal("folding changed the accumulated reply")
	}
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

func TestConversationEventLogFoldsOnlyTheExactChunkShape(t *testing.T) {
	frames := []json.RawMessage{
		conversationChunk("g1", "agent_message_chunk", "a"),
		conversationChunk("g2", "agent_message_chunk", "b"),
		conversationChunk("g2", "agent_thought_chunk", "c"),
		json.RawMessage(`{"op":"event","opId":"g2","data":{"sessionId":"agent-1","type":"session_update","update":{"sessionUpdate":"agent_thought_chunk","messageId":"m1","content":{"type":"text","text":"d"}}}}`),
		json.RawMessage(`{"op":"event","opId":"g2","data":{"sessionId":"agent-1","type":"session_update","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"image","text":"e"}}}}`),
		json.RawMessage(`{"op":"event","opId":"g2","data":{"sessionId":"agent-1","type":"session_update","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":7}}}}`),
		json.RawMessage(`{"op":"event","data":{"type":"session_update","update":"bad"}}`),
		json.RawMessage(`not json`),
		conversationChunk("g2", "agent_thought_chunk", "f"),
		conversationChunk("g2", "agent_thought_chunk", "g"),
	}
	l := foldConversationFrames(frames)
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
type streamChat struct {
	frames []json.RawMessage
	start  <-chan struct{}
}

func (s streamChat) ChatWithTimeout(ctx context.Context, _ uint, _ string, _ []blob.PromptImage, _ time.Duration, _ *messageapi.ChatExecution, onEvent func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
	select {
	case <-s.start:
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
	for _, f := range s.frames {
		onEvent(f)
	}
	return &tokens.TokenUsage{}, nil, nil
}

func (streamChat) Cancel(uint) {}

func TestConversationSavesTheWholeTimelineOfALongTurn(t *testing.T) {
	conversation := turnFixture(t, 3, t.TempDir())
	raw := longConversationTurn()
	start := make(chan struct{})
	conversation.SetChatterForTest(streamChat{frames: raw, start: start})
	view, err := startWithMessage(t, conversation, "go")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = conversation.Close(context.Background(), view.ID, "alice") }()
	// Subscribe before releasing the in-process backend. Live events keep
	// their original boundaries even when the saved timeline folds text.
	chat := conversation.lookup(view.ID)
	if chat == nil {
		t.Fatal("missing long-turn worker")
	}
	events, stop := chat.stream.Subscribe(func() (map[string]any, bool) { return nil, false }, -1)
	defer stop()
	close(start)
	checkLongTurnFrames(t, events, raw)
	var reply conversationschema.ConversationMessage
	sandboxtest.WaitForWithin(t, "assistant reply", 30*time.Second, func() bool {
		msgs, err := conversation.Messages(view.ID, "alice")
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range msgs {
			if m.Role == messageapi.ConversationMessageRoleAssistant {
				reply = m
				return true
			}
		}
		return false
	})
	if len(raw) <= 6000 || len(reply.Events) > 30 {
		t.Fatalf("saved %d frames for %d streamed", len(reply.Events), len(raw))
	}
	got, want := conversationReplyOf(reply.Events), conversationReplyOf(raw)
	if got.Text() != want.Text() || !strings.HasSuffix(got.Text(), "Final answer.") || !reflect.DeepEqual(got.Steers(), want.Steers()) || len(got.Tools()) != 3 {
		t.Fatalf("saved reply = %q %v %d tools", got.Text(), got.Steers(), len(got.Tools()))
	}
}

// Each batch gets its own progress deadline. Control frames share the WS
// sequence but cannot substitute for any of the expected ACP frames.
func checkLongTurnFrames(t *testing.T, events <-chan turnqueue.Event, raw []json.RawMessage) {
	t.Helper()
	const batch = 1024
	const limit = 30 * time.Second
	timer := time.NewTimer(limit)
	defer timer.Stop()
	last := -1
	for i := 0; i < len(raw); {
		select {
		case ev, ok := <-events:
			if !ok || ev.Event == turnqueue.EventTurnDone || ev.Event == turnqueue.EventError {
				t.Fatalf("stream ended after %d of %d frames", i, len(raw))
			}
			if ev.Seq >= 0 {
				if last >= 0 && ev.Seq != last+1 {
					t.Fatalf("stream sequence jumped from %d to %d", last, ev.Seq)
				}
				last = ev.Seq
			}
			if ev.Type != turnqueue.FrameAcp {
				continue
			}
			if ev.Seq < 0 || !bytes.Equal(ev.Data, raw[i]) {
				t.Fatalf("unexpected ACP frame %d at seq %d", i, ev.Seq)
			}
			i++
			if i%batch == 0 {
				timer.Reset(limit)
			}
		case <-timer.C:
			t.Fatalf("timed out after %d of %d frames", i, len(raw))
		}
	}
}

func TestConversationEventLogSnapshotIncludesTheOpenChunk(t *testing.T) {
	var l acpchunk.EventLog
	if !l.Empty() || l.Frames() != nil {
		t.Fatal("new log is not empty")
	}
	l.Add(conversationChunk("g1", "agent_message_chunk", "Hel"))
	l.Add(conversationChunk("g1", "agent_message_chunk", "lo"))
	first := l.Frames()
	if l.Empty() || len(first) != 1 || !strings.Contains(string(first[0]), `"text":"Hello"`) {
		t.Fatalf("snapshot = %s", first)
	}
	first[0][0] = 'x'
	l.Add(conversationChunk("g1", "agent_message_chunk", "!"))
	if got := l.Frames(); len(got) != 1 || !strings.Contains(string(got[0]), `"text":"Hello!"`) {
		t.Fatalf("snapshot after more text = %s", got)
	}
}
