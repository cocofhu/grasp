package acp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestWorkflowTurnFramesSelectOnlyTheRecordedOperation(t *testing.T) {
	history := []json.RawMessage{
		json.RawMessage(`{"type":"prompt_begin","opId":"old"}`),
		json.RawMessage(`{"type":"prompt_done","stopReason":"end_turn","usage":{"outputTokens":2}}`),
		json.RawMessage(`{"type":"prompt_begin","opId":"wanted"}`),
		json.RawMessage(`{"type":"prompt_done","stopReason":"end_turn","usage":{"outputTokens":9}}`),
		json.RawMessage(`{"type":"prompt_begin","opId":"new"}`),
	}
	got := workflowTurnFrames(history, "wanted")
	if len(got) != 2 || string(got[0]) != string(history[2]) || string(got[1]) != string(history[3]) {
		t.Fatalf("frames for the original operation: %q", got)
	}
	if frames := workflowTurnFrames(history, "missing"); len(frames) != 0 {
		t.Fatalf("received another operation's frames: %q", frames)
	}
}

func rawFrames(t *testing.T, frames ...string) []json.RawMessage {
	t.Helper()
	out := make([]json.RawMessage, len(frames))
	for i, f := range frames {
		out[i] = json.RawMessage(f)
	}
	return out
}

const (
	beginA = `{"type":"prompt_begin","opId":"a"}`
	msgA   = `{"type":"session_update","update":{"sessionUpdate":"agent_message_chunk","content":{"text":"first"}}}`
	doneA  = `{"type":"prompt_done","opId":"a"}`
	beginB = `{"op":"event","data":{"type":"prompt_begin","opId":"b"}}`
	msgB   = `{"type":"session_update","update":{"sessionUpdate":"agent_message_chunk","content":{"text":"nudge"}}}`
)

func TestFirstTurnFrames(t *testing.T) {
	if _, ok := FirstTurnFrames(nil); ok {
		t.Fatal("empty log has no turn")
	}
	if _, ok := FirstTurnFrames(rawFrames(t, msgA)); ok {
		t.Fatal("log without prompt_begin has no turn")
	}
	got, ok := FirstTurnFrames(rawFrames(t, `{"type":"available_commands"}`, beginA, msgA, doneA, beginB, msgB))
	if !ok || len(got) != 3 || string(got[0]) != beginA || string(got[2]) != doneA {
		t.Fatalf("first turn = %s ok=%v", got, ok)
	}
}

func TestReplayTurn(t *testing.T) {
	c := &ACPClient{}
	res, err := c.ReplayTurn(rawFrames(t, beginA, msgA, doneA))
	if err != nil || res.Narration != "first" {
		t.Fatalf("res=%+v err=%v", res, err)
	}

	if _, err := c.ReplayTurn(rawFrames(t, beginA, msgA)); !errors.Is(err, ErrConnClosed) {
		t.Fatalf("missing prompt_done: err = %v, want ErrConnClosed", err)
	}

	_, err = c.ReplayTurn(rawFrames(t, beginA, msgA, `{"type":"prompt_done","stopReason":"stuck"}`))
	if !errors.Is(err, ErrAgentStuck) || !strings.Contains(err.Error(), "已被终止") {
		t.Fatalf("stuck: err = %v", err)
	}

	if _, err := c.ReplayTurn(rawFrames(t, beginA, `{"type":"prompt_done","stopReason":"timeout"}`)); !errors.Is(err, ErrSandboxTurnTimeout) {
		t.Fatalf("empty timeout: err = %v", err)
	}
	res, err = c.ReplayTurn(rawFrames(t, beginA, msgA, `{"type":"prompt_done","stopReason":"timeout"}`))
	if err != nil || res.Narration != "first" {
		t.Fatalf("timeout with content keeps the result: res=%+v err=%v", res, err)
	}
}

func TestWaitBridgeKnownAndAwaitTurnWithoutConnection(t *testing.T) {
	c := NewACPClient("127.0.0.1", 1)
	close(c.done)
	if _, ok := c.WaitBridgeKnown(context.Background(), time.Second); ok {
		t.Fatal("closed connection must not report a known bridge")
	}
	if err := c.AwaitTurn(context.Background(), "a"); !errors.Is(err, ErrConnClosed) {
		t.Fatalf("err = %v, want ErrConnClosed", err)
	}
}

func TestRecoverWorkflowTurnWaitsForItsOwnOperationWithoutResubmitting(t *testing.T) {
	connected := make(chan *websocket.Conn, 1)
	h, p := wsServer(t, func(conn *websocket.Conn, op string, _ map[string]any) {
		if op != "connect" {
			t.Errorf("unexpected operation during recovery: %s", op)
			return
		}
		_ = conn.WriteJSON(map[string]any{"op": "connected", "sessionId": "s"})
		_ = conn.WriteJSON(queueStateFrame(true, "a", 0))
		connected <- conn
	})
	c := connectAndClient(t, h, p)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if st, ok := c.WaitBridgeKnown(ctx, 2*time.Second); !ok || st.RunningOpID != "a" {
		t.Fatalf("missing in-flight turn: %+v", st)
	}
	conn := <-connected
	lh, lp := eventLogServer(t, []map[string]any{
		{"type": "prompt_begin", "opId": "old"}, chunkEvent("stale"), {"type": "prompt_done", "opId": "old"},
		{"type": "prompt_begin", "opId": "a"}, chunkEvent("recorded"), {"type": "prompt_done", "opId": "a"},
		{"type": "prompt_begin", "opId": "partial"},
	}, 3, false, 200)
	reader := NewEventLogReader(lh, lp, testBridgePassword)
	var frames []json.RawMessage
	var result *ChatResult
	done := make(chan error, 1)
	go func() {
		var err error
		result, err = c.RecoverWorkflowTurn(ctx, "a", reader, func(raw json.RawMessage) { frames = append(frames, raw) })
		done <- err
	}()
	for c.readers.Load() == 0 {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case err := <-done:
			t.Fatalf("recovery ended before the operation: %v", err)
		case <-time.After(time.Millisecond):
		}
	}
	for _, frame := range []map[string]any{
		tagged(doneFrame(), "old"), {"op": "liveness", "opId": "old"},
		{"op": "liveness", "opId": "a"}, {"op": "liveness", "opId": "a"},
		tagged(chunkFrame("live"), "a"), tagged(doneFrame(), "a"),
		queueStateFrame(false, "", 0),
	} {
		if err := conn.WriteJSON(frame); err != nil {
			t.Fatal(err)
		}
	}
	if err := <-done; err != nil || result == nil || result.OpID != "a" || result.Narration != "recorded" || len(frames) != 3 {
		t.Fatalf("replayed result=%+v frames=%s err=%v", result, frames, err)
	}
	if _, err := c.RecoverWorkflowTurn(ctx, "missing", reader, nil); err == nil {
		t.Fatal("missing operation succeeded")
	}
	if _, err := c.RecoverWorkflowTurn(ctx, "partial", reader, nil); !errors.Is(err, ErrConnClosed) {
		t.Fatalf("unfinished operation: %v", err)
	}
}
