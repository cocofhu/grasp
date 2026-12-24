package acp

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func rawFrames(t *testing.T, frames ...string) []json.RawMessage {
	t.Helper()
	out := make([]json.RawMessage, len(frames))
	for i, f := range frames {
		out[i] = json.RawMessage(f)
	}
	return out
}

const (
	beginA = `{"op":"event","opId":"a","data":{"type":"prompt_begin","opId":"a"}}`
	msgA   = `{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"agent_message_chunk","content":{"text":"first"}}}}`
	doneA  = `{"op":"event","opId":"a","data":{"type":"prompt_done","opId":"a"}}`
)

func TestReplayTurn(t *testing.T) {
	c := &ACPClient{}
	res, err := c.ReplayTurn(rawFrames(t, beginA, msgA, doneA))
	if err != nil || res.Narration != "first" {
		t.Fatalf("res=%+v err=%v", res, err)
	}

	if _, err := c.ReplayTurn(rawFrames(t, beginA, msgA)); !errors.Is(err, ErrConnClosed) {
		t.Fatalf("missing prompt_done: err = %v, want ErrConnClosed", err)
	}

	_, err = c.ReplayTurn(rawFrames(t, beginA, msgA, `{"op":"event","data":{"type":"prompt_done","stopReason":"stuck"}}`))
	if !errors.Is(err, ErrAgentStuck) || !strings.Contains(err.Error(), "was stopped") {
		t.Fatalf("stuck: err = %v", err)
	}

	if _, err := c.ReplayTurn(rawFrames(t, beginA, `{"op":"event","data":{"type":"prompt_done","stopReason":"timeout"}}`)); !errors.Is(err, ErrSandboxTurnTimeout) {
		t.Fatalf("empty timeout: err = %v", err)
	}
	res, err = c.ReplayTurn(rawFrames(t, beginA, msgA, `{"op":"event","data":{"type":"prompt_done","stopReason":"timeout"}}`))
	if err != nil || res.Narration != "first" {
		t.Fatalf("timeout with content keeps the result: res=%+v err=%v", res, err)
	}
}
