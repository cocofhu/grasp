package turnqueue

import (
	"errors"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	turnqueueschema "github.com/cocofhu/grasp/internal/turnqueue/schema"
)

type admissionKey string

func (k admissionKey) ReceiptKey() (string, string) { return string(k), "digest" }

func TestForwardAdmissionRequiresUnsettledKeyForReroute(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	p := NewPendingStore(db)
	ctx := t.Context()
	const key = admissionKey("request")
	head := PendingTurn{ID: "head", Started: true, Payload: []byte(`{"ID":"head","Claim":"new"}`)}
	if err := p.Save("session", []PendingTurn{head}); err != nil {
		t.Fatal(err)
	}
	if p.canReroute(ctx, "session", "head", "old", admissionKey("")) ||
		p.canReroute(ctx, "session", "head", "new", key) ||
		!p.canReroute(ctx, "session", "head", "old", key) {
		t.Fatal("mismatched claim or request guard")
	}
	for _, id := range []string{"session", "peer"} {
		if err := db.Create(&turnqueueschema.ChatReceipt{SessionID: id, RequestID: "request", TurnID: "input", Digest: "digest"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if p.canReroute(ctx, "session", "head", "old", key) {
		t.Fatal("admitted input offered twice")
	}
	if err := p.ConfirmSteer("session", "input"); err != nil {
		t.Fatal(err)
	}
	if err := p.ConfirmSteer("session", "input"); err != nil {
		t.Fatal(err)
	}
	if got, err := p.steerReceipt(ctx, "session", "request", "input"); err != nil || got != SteerOutcomeJoined {
		t.Fatalf("confirmation %q %v", got, err)
	}
	if got, err := p.steerReceipt(ctx, "peer", "request", "input"); err != nil || got != SteerOutcomeUnset {
		t.Fatalf("other session %q %v", got, err)
	}
	if err := p.SaveSteerReceipt(ctx, "peer", "request", "input", SteerOutcomeNext); err != nil {
		t.Fatal(err)
	}
	if err := p.ConfirmSteer("peer", "input"); err != nil {
		t.Fatal(err)
	}
	if got, err := p.steerReceipt(ctx, "peer", "request", "input"); err != nil || got != SteerOutcomeNext {
		t.Fatalf("late event replaced %q %v", got, err)
	}
}

func TestForwardAdmissionBeforePublishingPayload(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	p := NewPendingStore(db)
	ctx := t.Context()
	failed := errors.New("encoding failed")
	encode := func() ([]byte, error) { return nil, failed }
	key := admissionKey("request")
	if _, remote, err := p.ForwardAdmission(ctx, "empty", key, encode); remote || err != nil {
		t.Fatalf("idle queue %v %v", remote, err)
	}
	head := PendingTurn{ID: "head", Started: true, Payload: []byte(`{}`)}
	if err := p.Save("session", []PendingTurn{head}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.ForwardAdmission(ctx, "session", key, encode); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("missing claim %v", err)
	}
	head.Payload = []byte("invalid-claim")
	if err := p.Save("session", []PendingTurn{head}); err != nil {
		t.Fatal(err)
	}
	if _, remote, err := p.ForwardAdmission(ctx, "session", key, encode); !remote || err == nil || errors.Is(err, failed) {
		t.Fatalf("invalid claim should block forwarding before encoding: %v %v", remote, err)
	}
	head.Payload = []byte(`{"ID":"head","Claim":"current"}`)
	if err := p.Save("session", []PendingTurn{head}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.ForwardAdmission(ctx, "session", key, encode); !errors.Is(err, failed) {
		t.Fatalf("encoding error %v", err)
	}
	if !p.matches("session", []PendingTurn{head}) {
		t.Fatal("failed forwarding modified queue")
	}
}

func TestForwardAdmissionRejectsUnreadableInputs(t *testing.T) {
	ctx := t.Context()
	p := NewPendingStore(databasetest.TemporarySQLite(t))
	h := newHarness()
	cfg := h.config()
	unavailable := New(cfg)
	if err := unavailable.applyAdmission(ctx, p, "unknown", nil); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("worker without admission support: %v", err)
	}
	badInput := errors.New("invalid forwarded input")
	cfg.DecodeAdmission = func([]byte) (*testItem, Admit[*testItem], error) {
		return nil, nil, badInput
	}
	queue := New(cfg)
	if err := queue.applyAdmission(ctx, p, "unknown", nil); err == nil || errors.Is(err, badInput) {
		t.Fatalf("invalid reference reached decoder: %v", err)
	}
	ref, err := p.storeAdmission(ctx, func() ([]byte, error) { return []byte("{}"), nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := queue.applyAdmission(ctx, p, ref, nil); !errors.Is(err, badInput) {
		t.Fatalf("decode failure: %v", err)
	}
	if !queue.Idle() {
		t.Fatal("unreadable input started a turn")
	}
}

// A slow payload read must not let an append or close addressed to the previous
// worker through after the pump has advanced to the next turn.
func TestForwardAdmissionRechecksOwnerAfterDecode(t *testing.T) {
	ctx := t.Context()
	p := NewPendingStore(databasetest.TemporarySQLite(t))
	ref, err := p.storeAdmission(ctx, func() ([]byte, error) { return []byte("{}"), nil })
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness()
	release := h.hold("first")
	h.hold("next")
	cfg := h.config()
	var queue *Session[*testItem]
	cfg.DecodeAdmission = func([]byte) (*testItem, Admit[*testItem], error) {
		close(release)
		waitFor(t, func() bool { item, ok := queue.Active(); return ok && item.id == "next" })
		return &testItem{id: "late"}, func(*testItem, bool, []*testItem) error {
			return errors.New("stale input reached admission guard")
		}, nil
	}
	queue = New(cfg)
	defer func() { queue.Cancel(true); h.waitIdle(t) }()
	for _, id := range []string{"first", "next", "waiting"} {
		if _, err := queue.Enqueue(&testItem{id: id}, nil); err != nil {
			t.Fatal(err)
		}
		if id == "first" {
			waitFor(t, func() bool { _, ok := queue.Active(); return ok })
		}
	}
	previous := func(item *testItem) bool { return item.id == "first" }
	if err := queue.applyAdmission(ctx, p, ref, previous); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("stale append: %v", err)
	}
	if stopped, err := queue.cancel(true, "first", previous); stopped || !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("stale close: %v %v", stopped, err)
	}
	if queue.CancelRequested() || queue.Snapshot().Waiting != 1 {
		t.Fatal("stale edit changed the next turn")
	}
}
