package turnqueue

import (
	"errors"
	"testing"
)

func TestSessionKeepsQueueWhenDurableTransitionFails(t *testing.T) {
	h := newHarness()
	h.hold("active")
	cfg := h.config()
	writeErr := errors.New("queue storage unavailable")
	cfg.Accept = func(item *testItem) error {
		if item.id == "rejected" {
			return writeErr
		}
		return nil
	}
	cfg.Order = func([]*testItem) error { return writeErr }
	canDrop := false
	cfg.Drop = func([]*testItem, DropReason) error {
		if !canDrop {
			return writeErr
		}
		return nil
	}
	s := New(cfg)
	if _, err := s.Enqueue(&testItem{id: "rejected"}, nil); !errors.Is(err, writeErr) || !s.Idle() {
		t.Fatalf("queue published an input before acceptance: %v", err)
	}
	if _, err := s.Enqueue(&testItem{id: "active"}, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return s.Snapshot().Busy })
	for _, id := range []string{"first", "second"} {
		if _, err := s.Enqueue(&testItem{id: id}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Reorder([]string{"second", "first"}); !errors.Is(err, writeErr) {
		t.Fatalf("reorder error: %v", err)
	}
	if err := s.Remove("first"); !errors.Is(err, writeErr) {
		t.Fatalf("remove error: %v", err)
	}
	if _, err := s.Steer(t.Context(), "second", nil); !errors.Is(err, writeErr) {
		t.Fatalf("steer reorder error: %v", err)
	}
	if err := s.CancelChecked(true); !errors.Is(err, writeErr) {
		t.Fatalf("cancel error: %v", err)
	}
	state := s.View()
	if !state.HasActive || s.CancelRequested() || len(state.Pending) != 2 || state.Pending[0].id != "first" {
		t.Fatalf("failed writes changed the displayed queue: %+v", state)
	}
	canDrop = true
	if err := s.CancelChecked(true); err != nil {
		t.Fatal(err)
	}
	h.waitIdle(t)
}
