package service

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"

	"backend/internal/provider"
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
	b.compactGeneration = "current"
	if got := b.ConnectedPayload(s)["compactGeneration"]; got != "current" {
		t.Fatalf("generation = %v", got)
	}
	c := dialBridge(t, b)
	submit := func(id, gen string) {
		t.Helper()
		if err := b.Compact(id, gen); err != nil {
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
	submit("stale", "earlier")
	result("stale", provider.CompactUnsupported)
	submit("same", "current")
	submit("same", "current")
	close(s.release)
	result("same", provider.CompactCompleted)
	result("same", provider.CompactCompleted)
	waitIdle(t, b)
	if s.calls.Load() != 1 || b.sess != s {
		t.Fatal("unexpected redispatch or restart")
	}
	if err := b.ChatWithLimits("/compact", "console", UserChatCommand, nil, 0, 0); err != nil {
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
	b.compactGeneration = "bound"
	c := dialBridge(t, b)
	if err := b.Compact("cancel", "bound"); err != nil {
		t.Fatal(err)
	}
	readUntil(t, c, func(f wsFrame) bool { return dataType(f) == "prompt_begin" })
	b.CancelPromptOp("cancel")
	frame := readUntil(t, c, func(f wsFrame) bool { return dataType(f) == "prompt_done" })
	var data struct{ StopReason string }
	if json.Unmarshal(frame.Data, &data) != nil || data.StopReason != "cancelled" {
		t.Fatalf("done = %s", frame.Data)
	}
	waitIdle(t, b)
}
