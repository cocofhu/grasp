package turnqueue

import (
	"context"
	"testing"
	"time"
)

type testHints struct {
	events   chan struct{}
	released bool
}

func (h *testHints) NotifyPeers(string) {}
func (h *testHints) Notify(string)      { h.events <- struct{}{} }
func (h *testHints) Watch(string) (<-chan struct{}, func()) {
	return h.events, func() { h.released = true }
}

func TestPollFollowsHintsAndFallsBackAfterDisconnect(t *testing.T) {
	h := &testHints{events: make(chan struct{}, 1)}
	p := NewPendingStore(nil).WithWakeups(h)
	h.Notify("active")
	close(h.events)
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	var count int
	for hint := range p.Poll(ctx, "active") {
		if hint != (count == 0) {
			t.Fatalf("unexpected wake %d hinted=%v", count, hint)
		}
		count++
		if count == 2 {
			break
		}
	}
	if !h.released || count != 2 {
		t.Fatalf("released=%v calls=%d", h.released, count)
	}
}

func TestCancelPendingWake(t *testing.T) {
	h := &testHints{events: make(chan struct{})}
	p := NewPendingStore(nil).WithWakeups(h)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() { h.Notify("active"); cancel() }()
	for range p.Poll(ctx, "active") {
		t.Fatal("read after shutdown")
	}
	if !h.released {
		t.Fatal("subscription leaked")
	}
}
