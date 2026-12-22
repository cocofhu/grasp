package turnqueue

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func pendingIDs(s *Session[*testItem]) []string {
	var ids []string
	for _, it := range s.View().Pending {
		ids = append(ids, it.id)
	}
	return ids
}

func steerSession(t *testing.T, h *harness, result SteerResult) (*Session[*testItem], *atomic.Int32, *[]string) {
	t.Helper()
	var cancels atomic.Int32
	var offered []string
	cfg := h.config()
	cfg.Capacity = 8
	cfg.CancelTurn = func() { cancels.Add(1) }
	cfg.SteerTurn = func(_ context.Context, active, item *testItem, _ func(*testItem) bool) SteerResult {
		offered = append(offered, active.id+"<-"+item.id)
		return result
	}
	s := New(cfg)
	_, _ = s.Enqueue(&testItem{id: "a"}, nil)
	waitFor(t, func() bool { active, ok := s.Active(); return ok && active.id == "a" })
	for _, id := range []string{"b", "c", "d"} {
		_, _ = s.Enqueue(&testItem{id: id}, nil)
	}
	return s, &cancels, &offered
}

func TestSteerJoinsActiveTurn(t *testing.T) {
	h := newHarness()
	gate := h.hold("a")
	s, cancels, offered := steerSession(t, h, SteerJoined)
	out, err := s.Steer(context.Background(), "c", nil)
	if err != nil || out != SteerOutcomeJoined {
		t.Fatalf("steer = %q %v", out, err)
	}
	if got := pendingIDs(s); !slices.Equal(got, []string{"b", "d"}) || cancels.Load() != 0 || s.CancelRequested() {
		t.Fatalf("pending=%v cancels=%d", got, cancels.Load())
	}
	if !slices.Equal(*offered, []string{"a<-c"}) {
		t.Fatalf("offered = %v", *offered)
	}
	if qs := h.last(EventQueueState); qs["waiting"] != 2 {
		t.Fatalf("queue_state after steer = %v", qs)
	}
	close(gate)
	h.waitIdle(t)
	h.mu.Lock()
	ran := slices.Clone(h.ran)
	h.mu.Unlock()
	if !slices.Equal(ran, []string{"a", "b", "d"}) {
		t.Fatalf("a joined item must not run again: %v", ran)
	}
}

func TestSteerRejectedInterruptsAndRunsNext(t *testing.T) {
	h := newHarness()
	h.hold("a")
	h.hold("d")
	s, cancels, _ := steerSession(t, h, SteerRejected)
	out, err := s.Steer(context.Background(), "d", nil)
	if err != nil || out != SteerOutcomeNext || cancels.Load() != 1 {
		t.Fatalf("steer = %q %v cancels=%d", out, err, cancels.Load())
	}
	waitFor(t, func() bool { active, ok := s.Active(); return ok && active.id == "d" })
	if got := pendingIDs(s); !slices.Equal(got, []string{"b", "c"}) {
		t.Fatalf("pending = %v", got)
	}
	if done := h.last(EventTurnDone); done == nil || done["interrupted"] != true {
		t.Fatalf("the interrupted turn must end as interrupted: %v", done)
	}
	s.Cancel(true)
	h.waitIdle(t)
}

func TestSteerAfterTurnEndedDoesNotInterrupt(t *testing.T) {
	h := newHarness()
	gate := h.hold("a")
	s, cancels, _ := steerSession(t, h, SteerDeferred)
	out, err := s.Steer(context.Background(), "d", nil)
	if err != nil || out != SteerOutcomeNext || cancels.Load() != 0 || s.CancelRequested() {
		t.Fatalf("steer = %q %v cancels=%d", out, err, cancels.Load())
	}
	if got := pendingIDs(s); !slices.Equal(got, []string{"d", "b", "c"}) {
		t.Fatalf("pending = %v", got)
	}
	close(gate)
	h.waitIdle(t)
	h.mu.Lock()
	defer h.mu.Unlock()
	if !slices.Equal(h.ran, []string{"a", "d", "b", "c"}) {
		t.Fatalf("ran = %v", h.ran)
	}
}

func TestSteerWithoutRuntimeHookInterrupts(t *testing.T) {
	h := newHarness()
	h.hold("a")
	cfg := h.config()
	var cancels atomic.Int32
	cfg.CancelTurn = func() { cancels.Add(1) }
	s := New(cfg)
	_, _ = s.Enqueue(&testItem{id: "a"}, nil)
	waitFor(t, func() bool { return s.Snapshot().Busy })
	_, _ = s.Enqueue(&testItem{id: "b"}, nil)
	if out, err := s.Steer(context.Background(), "b", nil); err != nil || out != SteerOutcomeNext || cancels.Load() != 1 {
		t.Fatalf("steer = %q %v cancels=%d", out, err, cancels.Load())
	}
	h.waitIdle(t)
}

func TestSteerErrors(t *testing.T) {
	h := newHarness()
	gate := h.hold("a")
	s, _, _ := steerSession(t, h, SteerJoined)
	if _, err := s.Steer(context.Background(), " ", nil); err == nil {
		t.Fatal("empty id")
	}
	if _, err := s.Steer(context.Background(), "a", nil); !errors.Is(err, ErrItemActive) {
		t.Fatalf("active item: %v", err)
	}
	if _, err := s.Steer(context.Background(), "zz", nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown item: %v", err)
	}
	close(gate)
	h.waitIdle(t)
}

func TestSteerPanicIsRejection(t *testing.T) {
	h := newHarness()
	h.hold("a")
	cfg := h.config()
	cfg.SteerTurn = func(context.Context, *testItem, *testItem, func(*testItem) bool) SteerResult { panic("boom") }
	s := New(cfg)
	_, _ = s.Enqueue(&testItem{id: "a"}, nil)
	waitFor(t, func() bool { return s.Snapshot().Busy })
	_, _ = s.Enqueue(&testItem{id: "b"}, nil)
	if out, err := s.Steer(context.Background(), "b", nil); err != nil || out != SteerOutcomeNext {
		t.Fatalf("steer = %q %v", out, err)
	}
	s.Cancel(true)
	h.waitIdle(t)
}

func TestSteerItemRemovedDuringDelivery(t *testing.T) {
	for _, result := range []SteerResult{SteerJoined, SteerRejected} {
		h := newHarness()
		gate := h.hold("a")
		cfg := h.config()
		var s *Session[*testItem]
		cfg.SteerTurn = func(_ context.Context, _, item *testItem, _ func(*testItem) bool) SteerResult {
			_ = s.Remove(item.id)
			return result
		}
		s = New(cfg)
		_, _ = s.Enqueue(&testItem{id: "a"}, nil)
		waitFor(t, func() bool { return s.Snapshot().Busy })
		_, _ = s.Enqueue(&testItem{id: "b"}, nil)
		out, err := s.Steer(context.Background(), "b", nil)
		if result == SteerJoined && (err != nil || out != SteerOutcomeJoined) {
			t.Fatalf("delivered then removed = %q %v", out, err)
		}
		if result == SteerRejected && !errors.Is(err, ErrNotFound) {
			t.Fatalf("rejected then removed = %q %v", out, err)
		}
		close(gate)
		h.waitIdle(t)
	}
}

func TestCancelEndsAnInFlightSteer(t *testing.T) {
	for _, clearQueue := range []bool{false, true} {
		h := newHarness()
		h.hold("a")
		cfg := h.config()
		cfg.Capacity = 8
		var cancels atomic.Int32
		cfg.CancelTurn = func() { cancels.Add(1) }
		delivering := make(chan struct{})
		cfg.SteerTurn = func(ctx context.Context, _, _ *testItem, _ func(*testItem) bool) SteerResult {
			close(delivering)
			<-ctx.Done()
			return SteerRejected
		}
		s := New(cfg)
		_, _ = s.Enqueue(&testItem{id: "a"}, nil)
		waitFor(t, func() bool { return s.Snapshot().Busy })
		_, _ = s.Enqueue(&testItem{id: "b"}, nil)
		_, _ = s.Enqueue(&testItem{id: "c"}, nil)
		steered := make(chan SteerOutcome, 1)
		go func() {
			out, _ := s.Steer(context.Background(), "c", nil)
			steered <- out
		}()
		<-delivering
		stale := make(chan bool, 1)
		go func() { stale <- s.CancelActive("other", clearQueue) }()
		select {
		case <-steered:
			t.Fatal("a cancel of another turn ended the steer")
		case <-time.After(50 * time.Millisecond):
		}
		cancelled := make(chan struct{})
		go func() { s.Cancel(clearQueue); close(cancelled) }()
		select {
		case <-cancelled:
		case <-time.After(2 * time.Second):
			t.Fatal("cancel waited for the steer delivery")
		}
		if out := <-steered; out != SteerOutcomeNext || cancels.Load() != 1 || <-stale {
			t.Fatalf("steer = %q, interrupts = %d", out, cancels.Load())
		}
		h.waitIdle(t)
		want := []string{"a", "c", "b"}
		if clearQueue {
			want = []string{"a"}
		}
		h.mu.Lock()
		ran := slices.Clone(h.ran)
		h.mu.Unlock()
		if !slices.Equal(ran, want) {
			t.Fatalf("clearQueue=%v ran %v, want %v", clearQueue, ran, want)
		}
	}
}

func TestASteerOutlivesItsCaller(t *testing.T) {
	h := newHarness()
	gate := h.hold("a")
	cfg := h.config()
	cfg.Capacity = 8
	var cancels atomic.Int32
	cfg.CancelTurn = func() { cancels.Add(1) }
	cfg.SteerTurn = func(ctx context.Context, _, _ *testItem, _ func(*testItem) bool) SteerResult {
		select {
		case <-ctx.Done():
			return SteerRejected
		case <-time.After(80 * time.Millisecond):
			return SteerJoined
		}
	}
	s := New(cfg)
	_, _ = s.Enqueue(&testItem{id: "a"}, nil)
	waitFor(t, func() bool { return s.Snapshot().Busy })
	_, _ = s.Enqueue(&testItem{id: "b"}, nil)
	_, _ = s.Enqueue(&testItem{id: "c"}, nil)
	ctx, leave := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer leave()
	if out, err := s.Steer(ctx, "c", nil); err != nil || out != SteerOutcomeJoined || cancels.Load() != 0 {
		t.Fatalf("a delivery whose caller left was abandoned: %q %v, interrupts = %d", out, err, cancels.Load())
	}
	if got := pendingIDs(s); !slices.Equal(got, []string{"b"}) {
		t.Fatalf("pending = %v", got)
	}
	close(gate)
	h.waitIdle(t)
}

func steerMark(items any, id string) any {
	list, _ := items.([]map[string]any)
	for _, it := range list {
		if it["id"] == id {
			return it["steer"]
		}
	}
	return nil
}

func TestSteerMarksTheItemPendingWhileDelivering(t *testing.T) {
	h := newHarness()
	gate := h.hold("a")
	cfg := h.config()
	cfg.Capacity = 8
	var seen any
	cfg.SteerTurn = func(context.Context, *testItem, *testItem, func(*testItem) bool) SteerResult {
		seen = steerMark(h.last(EventQueueState)["items"], "b")
		return SteerJoined
	}
	s := New(cfg)
	_, _ = s.Enqueue(&testItem{id: "a"}, nil)
	waitFor(t, func() bool { return s.Snapshot().Busy })
	_, _ = s.Enqueue(&testItem{id: "b"}, nil)
	if out, err := s.Steer(context.Background(), "b", nil); err != nil || out != SteerOutcomeJoined {
		t.Fatalf("steer = %q %v", out, err)
	}
	if seen != string(SteerMarkPending) {
		t.Fatalf("queue_state during delivery marked b %v", seen)
	}
	close(gate)
	h.waitIdle(t)
}

// An item the active turn handed back waits for that turn instead of
// interrupting it, marked so viewers can say so.
func TestSteerDeclinedWaitsForTheActiveTurn(t *testing.T) {
	h := newHarness()
	gate := h.hold("a")
	s, cancels, _ := steerSession(t, h, SteerDeclined)
	out, err := s.Steer(context.Background(), "d", nil)
	if err != nil || out != SteerOutcomeQueued || cancels.Load() != 0 || s.CancelRequested() {
		t.Fatalf("steer = %q %v cancels=%d", out, err, cancels.Load())
	}
	if got := pendingIDs(s); !slices.Equal(got, []string{"d", "b", "c"}) {
		t.Fatalf("pending = %v", got)
	}
	items := h.last(EventQueueState)["items"]
	if steerMark(items, "d") != string(SteerMarkQueued) || steerMark(items, "b") != nil {
		t.Fatalf("queue_state after a declined steer = %v", items)
	}
	close(gate)
	h.waitIdle(t)
	h.mu.Lock()
	ran := slices.Clone(h.ran)
	h.mu.Unlock()
	if !slices.Equal(ran, []string{"a", "d", "b", "c"}) {
		t.Fatalf("ran = %v", ran)
	}
	if done := h.last(EventTurnDone); done == nil || done["interrupted"] == true {
		t.Fatalf("no turn was interrupted: %v", done)
	}
	if len(s.Snapshot().Items) != 0 || len(s.steerMarks) != 0 {
		t.Fatalf("marks left behind: %v", s.steerMarks)
	}
}

// A runtime that never answers is given up on shortly after the turn ends;
// the item then runs next without interrupting anything.
func TestSteerDeliveryEndsWithTheActiveTurn(t *testing.T) {
	old := steerTurnEndGrace
	steerTurnEndGrace = 20 * time.Millisecond
	t.Cleanup(func() { steerTurnEndGrace = old })
	h := newHarness()
	gate := h.hold("a")
	cfg := h.config()
	cfg.Capacity = 8
	var cancels atomic.Int32
	cfg.CancelTurn = func() { cancels.Add(1) }
	delivering := make(chan struct{})
	cfg.SteerTurn = func(ctx context.Context, _, _ *testItem, _ func(*testItem) bool) SteerResult {
		close(delivering)
		<-ctx.Done()
		return SteerDeclined
	}
	s := New(cfg)
	_, _ = s.Enqueue(&testItem{id: "a"}, nil)
	waitFor(t, func() bool { return s.Snapshot().Busy })
	_, _ = s.Enqueue(&testItem{id: "b"}, nil)
	steered := make(chan SteerOutcome, 1)
	go func() {
		out, _ := s.Steer(context.Background(), "b", nil)
		steered <- out
	}()
	<-delivering
	select {
	case out := <-steered:
		t.Fatalf("delivery ended while the turn was running: %q", out)
	case <-time.After(5 * steerTurnEndGrace):
	}
	close(gate)
	select {
	case out := <-steered:
		if out != SteerOutcomeNext || cancels.Load() != 0 {
			t.Fatalf("steer = %q, interrupts = %d", out, cancels.Load())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("delivery outlived the turn")
	}
	h.waitIdle(t)
	h.mu.Lock()
	defer h.mu.Unlock()
	if !slices.Equal(h.ran, []string{"a", "b"}) {
		t.Fatalf("ran = %v", h.ran)
	}
}

func TestSteerIdleSessionMovesToHead(t *testing.T) {
	h := newHarness()
	cfg := h.config()
	cfg.Capacity = 8
	s := New(cfg)
	s.SeedForTest([]*testItem{{id: "a"}, {id: "b"}})
	if out, err := s.Steer(context.Background(), "b", nil); err != nil || out != SteerOutcomeNext {
		t.Fatalf("steer = %q %v", out, err)
	}
	if got := pendingIDs(s); !slices.Equal(got, []string{"b", "a"}) {
		t.Fatalf("pending = %v", got)
	}
}

func TestSteerCannotClaimWithdrawnItem(t *testing.T) {
	h := newHarness()
	gate := h.hold("a")
	cfg := h.config()
	var s *Session[*testItem]
	cfg.SteerTurn = func(_ context.Context, _, item *testItem, claim func(*testItem) bool) SteerResult {
		if err := s.Remove(item.id); err != nil {
			t.Fatal(err)
		}
		if claim(item) {
			t.Fatal("withdrawn input reached delivery")
		}
		return SteerDeferred
	}
	s = New(cfg)
	_, _ = s.Enqueue(&testItem{id: "a"}, nil)
	waitFor(t, func() bool { return s.Snapshot().Busy })
	_, _ = s.Enqueue(&testItem{id: "b"}, nil)
	if _, err := s.Steer(t.Context(), "b", nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("steer error = %v", err)
	}
	close(gate)
	h.waitIdle(t)
}

func TestSteerClaimProtectsOnlyInFlightDelivery(t *testing.T) {
	h := newHarness()
	gate := h.hold("a")
	cfg := h.config()
	cfg.Capacity = 4
	var fail atomic.Bool
	cfg.Persist = func(_ *testItem, _ bool, _ []*testItem) error {
		if fail.Load() {
			return errors.New("store unavailable")
		}
		return nil
	}
	var s *Session[*testItem]
	attempts := 0
	cfg.SteerTurn = func(_ context.Context, _, item *testItem, claim func(*testItem) bool) SteerResult {
		if !claim(&testItem{id: item.id, text: "delivery intent"}) {
			return SteerDeferred
		}
		attempts++
		if err := s.Remove(item.id); !errors.Is(err, ErrRemoveActive) {
			t.Errorf("withdrawal during delivery: %v", err)
		}
		if err := s.Remove("other"); err != nil {
			t.Errorf("unrelated withdrawal: %v", err)
		}
		return SteerDeclined
	}
	s = New(cfg)
	for _, id := range []string{"a", "b", "other"} {
		if _, err := s.Enqueue(&testItem{id: id, text: "original"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, func() bool { return h.last(EventTurnBegin) != nil })
	fail.Store(true)
	if _, err := s.Steer(t.Context(), "b", nil); !errors.Is(err, ErrPendingSave) || attempts != 0 || len(s.View().SteerMarks) != 0 {
		t.Fatalf("failed claim: %v, attempts=%d", err, attempts)
	}
	fail.Store(false)
	if got, err := s.Steer(t.Context(), "b", nil); err != nil || got != SteerOutcomeQueued || attempts != 1 {
		t.Fatalf("retry: %q, %v, attempts=%d", got, err, attempts)
	}
	if pending := s.View().Pending; len(pending) != 1 || pending[0].text != "original" {
		t.Fatalf("handback did not restore the original waiter: %+v", pending)
	}
	if err := s.Remove("b"); err != nil {
		t.Fatalf("withdrawal after handback: %v", err)
	}
	close(gate)
	h.waitIdle(t)
}
