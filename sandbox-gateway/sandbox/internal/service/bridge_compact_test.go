package service

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"

	"backend/internal/provider"

	"github.com/cocofhu/grasp/link"
)

type compactStub struct {
	stubSess
	calls   atomic.Int32
	release chan struct{}
}

func (s *compactStub) Capabilities() provider.Capabilities {
	return provider.Capabilities{Compact: true}
}
func (s *compactStub) Compact(ctx context.Context) provider.Compaction {
	s.calls.Add(1)
	select {
	case <-s.release:
		return provider.Compaction{State: provider.CompactCompleted}
	case <-ctx.Done():
		return provider.Compaction{State: provider.CompactCancelled}
	}
}

func TestNativeCompactIsBoundAndReplayable(t *testing.T) {
	s := &compactStub{stubSess: stubSess{id: "one"}, release: make(chan struct{})}
	b := newTestBridge(s)
	b.sessHistory = true
	b.agentGeneration = 2
	if got := b.ConnectedPayload(s)["compactGeneration"]; got != uint64(2) {
		t.Fatalf("generation = %v", got)
	}
	c := dialBridge(t, b)
	submit := func(id string, gen uint64, epoch int64) {
		t.Helper()
		if err := b.Compact(Operation{OpID: link.TurnOperation(id), Epoch: epoch}, gen); err != nil {
			t.Fatal(err)
		}
	}
	result := func(id string, want provider.CompactState) {
		t.Helper()
		ev := readUntil(t, c, func(f wsFrame) bool { return f.OpID == id && dataType(f) == "context_command" })
		var data struct{ Compaction provider.Compaction }
		if json.Unmarshal(ev.Data, &data) != nil || data.Compaction.State != want {
			t.Fatalf("event = %s", ev.Data)
		}
		readUntil(t, c, func(f wsFrame) bool { return f.OpID == id && dataType(f) == "prompt_done" })
	}
	submit("stale", 1, 1)
	result(link.TurnOperation("stale"), provider.CompactUnsupported)
	submit("same", 2, 2)
	submit("same", 2, 2)
	close(s.release)
	result(link.TurnOperation("same"), provider.CompactCompleted)
	waitIdle(t, b)
	if s.calls.Load() != 1 || b.sess != s {
		t.Fatal("unexpected redispatch or restart")
	}
	b = newTestBridge(s)
	b.sessHistory = true
	c = dialBridge(t, b)
	if err := b.ChatWithLimits("/compact", Operation{OpID: "console"}, UserChatCommand, nil, 0, 0); err != nil {
		t.Fatal(err)
	}
	result("console", provider.CompactCompleted)
	waitIdle(t, b)
	if s.calls.Load() != 2 {
		t.Fatal("console bypassed native path")
	}
	t.Setenv("GRASP_DISABLE_NATIVE_COMPACTION", "stub")
	if _, ok := nativeCompactor(s); ok {
		t.Fatal("ignored disable list")
	}
}

func TestNativeCompactCancellation(t *testing.T) {
	s := &compactStub{stubSess: stubSess{id: "one"}, release: make(chan struct{})}
	b := newTestBridge(s)
	b.sessHistory = true
	b.agentGeneration = 2
	op := Operation{OpID: link.TurnOperation("cancel"), Epoch: 1}
	c := dialBridge(t, b)
	if err := b.Compact(op, 2); err != nil {
		t.Fatal(err)
	}
	readUntil(t, c, func(f wsFrame) bool { return dataType(f) == "prompt_begin" })
	b.CancelPromptOp(op)
	frame := readUntil(t, c, func(f wsFrame) bool { return dataType(f) == "prompt_done" })
	var data struct{ StopReason string }
	if json.Unmarshal(frame.Data, &data) != nil || data.StopReason != "cancelled" {
		t.Fatalf("done = %s", frame.Data)
	}
	waitIdle(t, b)
}
