package turnqueue

import (
	"context"
	"errors"
	"io/fs"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
)

type admissionKey struct{ request, digest string }

func (k admissionKey) ReceiptKey() (string, string) { return k.request, k.digest }

func TestForwardAdmissionRequiresUnsettledKeyForReroute(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	p := NewPendingStore(db)
	ctx := t.Context()
	const requestID, digest = "request", "digest"
	head := PendingTurn{ID: "head", Started: true, Payload: []byte(`{"ID":"head","Claim":"new"}`)}
	if err := p.Save("session", []PendingTurn{head}); err != nil {
		t.Fatal(err)
	}
	if p.canReroute(ctx, "session", "head", "new", requestID, digest) ||
		!p.canReroute(ctx, "session", "head", "old", requestID, digest) {
		t.Fatal("mismatched claim or request guard")
	}
	for _, id := range []string{"session", "peer"} {
		if err := db.Create(&turnqueueschema.ChatReceipt{SessionID: id, RequestID: "request", TurnID: "input", Digest: "digest"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if p.canReroute(ctx, "session", "head", "old", requestID, digest) {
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
	key := admissionKey{"request", "digest"}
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

func forwardedEdit(ref string) turnqueueschema.ChatQueueEdit {
	return turnqueueschema.ChatQueueEdit{ID: "edit", SessionID: "session", ItemIDs: []string{ref}}
}

func TestForwardAdmissionRejectsUnreadableInputs(t *testing.T) {
	ctx := t.Context()
	p := NewPendingStore(databasetest.TemporarySQLite(t))
	h := newHarness()
	cfg := h.config()
	unavailable := New(cfg)
	if err := unavailable.applyAdmission(ctx, p, forwardedEdit("unknown"), nil); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("worker without admission support: %v", err)
	}
	badInput := errors.New("invalid forwarded input")
	cfg.DecodeAdmission = func([]byte) (*testItem, Admit[*testItem], error) {
		return nil, nil, badInput
	}
	queue := New(cfg)
	if err := queue.applyAdmission(ctx, p, forwardedEdit("unknown"), nil); err == nil || errors.Is(err, badInput) {
		t.Fatalf("invalid reference reached decoder: %v", err)
	}
	ref, stop, err := p.Claims().StageTransfer(ctx, []byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if err := queue.applyAdmission(ctx, p, forwardedEdit(ref), nil); !errors.Is(err, badInput) {
		t.Fatalf("decode failure: %v", err)
	}
	if !queue.Idle() {
		t.Fatal("unreadable input started a turn")
	}
}

type forwardedTurn struct{ ID, Claim, Request string }

func (q forwardedTurn) ReceiptKey() (string, string) { return q.Request, "digest" }

func forwardQueue(t *testing.T, p *PendingStore, decode func([]byte) (forwardedTurn, Admit[forwardedTurn], error)) (*Session[forwardedTurn], chan struct{}) {
	t.Helper()
	first := make(chan struct{})
	queue := New(Config[forwardedTurn]{
		Capacity:        3,
		View:            func(item forwardedTurn) ItemView { return ItemView{ID: item.ID} },
		Persist:         Persister(p.Fenced(), "session", func(item forwardedTurn) string { return item.ID }),
		DecodeAdmission: decode,
		Publish:         func(string, map[string]any) {},
		Execute: func(ctx context.Context, item forwardedTurn) (bool, error) {
			if item.ID == "first" {
				select {
				case <-first:
				case <-ctx.Done():
				}
			} else {
				<-ctx.Done()
			}
			return false, nil
		},
	})
	t.Cleanup(func() { queue.Cancel(true); waitFor(t, queue.Idle) })
	if _, err := queue.Enqueue(forwardedTurn{ID: "first", Claim: "claim"}, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { _, ok := queue.Active(); return ok })
	return queue, first
}

// A slow payload read must not let an append or close addressed to the previous
// worker through after the pump has advanced to the next turn.
func TestForwardAdmissionRechecksOwnerAfterDecode(t *testing.T) {
	ctx := t.Context()
	p := NewPendingStore(databasetest.TemporarySQLite(t))
	ref, stop, err := p.Claims().StageTransfer(ctx, []byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	edit := forwardedEdit(ref)
	defer stop()
	var queue *Session[forwardedTurn]
	var release chan struct{}
	queue, release = forwardQueue(t, p, func([]byte) (forwardedTurn, Admit[forwardedTurn], error) {
		close(release)
		waitFor(t, func() bool { item, ok := queue.Active(); return ok && item.ID == "next" })
		return forwardedTurn{ID: "late", Request: "late"}, func(forwardedTurn, bool, []forwardedTurn) error {
			return errors.New("stale input reached admission guard")
		}, nil
	})
	for _, id := range []string{"next", "waiting"} {
		if _, err := queue.Enqueue(forwardedTurn{ID: id}, nil); err != nil {
			t.Fatal(err)
		}
	}
	previous := func(item forwardedTurn) error {
		if item.ID != "first" {
			return ErrQueueReplaced
		}
		return nil
	}
	if err := queue.applyAdmission(ctx, p, edit, previous); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("stale append: %v", err)
	}
	if stopped, err := queue.cancel(true, "first", previous); stopped || !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("stale close: %v %v", stopped, err)
	}
	if queue.CancelRequested() || queue.Snapshot().Waiting != 1 {
		t.Fatal("stale edit changed the next turn")
	}
}

func TestForwardedReceiptReservation(t *testing.T) {
	t.Run("sender exits during decode", func(t *testing.T) { checkForwardedReceipt(t, true) })
	t.Run("sender exits after acceptance", func(t *testing.T) { checkForwardedReceipt(t, false) })
}

// Interrupt the sender at either side of the reservation handoff. The owner
// already has a copy of the edit and can outlive its row and its HTTP request.
func checkForwardedReceipt(t *testing.T, duringDecode bool) {
	db := databasetest.TemporarySQLite(t)
	owner, peer := NewPendingStore(db), NewPendingStore(db)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	finished := make(chan error, 1)
	input := forwardedTurn{ID: "second", Claim: "second", Request: "request"}
	leave := func() {
		cancel()
		if err := <-finished; !errors.Is(err, context.Canceled) {
			t.Errorf("forward returned %v", err)
		}
		if busy := peer.Preparing("session", input.Request); busy == duringDecode {
			t.Errorf("preparing=%v duringDecode=%v", busy, duringDecode)
		}
		if duringDecode {
			// A new retry can hold the same request marker while the old
			// attempt no longer has a sender.
			retry, err := peer.HoldSubmission("session", input.Request)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(retry)
		}
	}
	queue, _ := forwardQueue(t, owner, func([]byte) (forwardedTurn, Admit[forwardedTurn], error) {
		if duringDecode {
			leave()
		}
		return input, func(forwardedTurn, bool, []forwardedTurn) error {
			if duringDecode {
				return errors.New("stale append reached admission guard")
			}
			leave()
			return nil
		}, nil
	})
	release, err := peer.HoldSubmission("session", input.Request)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		_, _, err := peer.ForwardAdmission(ctx, "session", input, func() ([]byte, error) { return []byte("{}"), nil })
		release()
		finished <- err
	}()
	var edit turnqueueschema.ChatQueueEdit
	waitFor(t, func() bool { return db.Where("session_id = ?", "session").Limit(1).Find(&edit).RowsAffected == 1 })
	err = queue.applyAdmission(t.Context(), owner, edit, func(q forwardedTurn) error {
		if q.Claim != edit.Claim {
			return ErrQueueReplaced
		}
		return nil
	})
	if _, err := peer.Claims().ReadTransfer(t.Context(), edit.ItemIDs[0]); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("sender left a transfer after cancellation: %v", err)
	}
	receipt, readErr := peer.Receipt(t.Context(), "session", input.Request, "digest")
	if readErr != nil {
		t.Fatal(readErr)
	}
	if duringDecode {
		if !errors.Is(err, ErrQueueReplaced) || receipt != "" || queue.Snapshot().Waiting != 0 {
			t.Fatalf("late append: %q %v", receipt, err)
		}
	} else if err != nil || receipt != input.ID || queue.Snapshot().Waiting != 1 || peer.Preparing("session", input.Request) {
		t.Fatalf("accepted append: %q %v", receipt, err)
	}
}

func TestForwardedAdmissionRequiresReceiptKey(t *testing.T) {
	p := NewPendingStore(databasetest.TemporarySQLite(t))
	if _, err := p.acceptForward(forwardedEdit("ref"), struct{}{}); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("unkeyed admission: %v", err)
	}
	for _, item := range []admissionKey{{request: "request"}, {digest: "digest"}} {
		if _, _, err := p.ForwardAdmission(t.Context(), "session", item, nil); !errors.Is(err, ErrQueueReplaced) {
			t.Fatalf("invalid forward: %v", err)
		}
		if _, err := p.acceptForward(forwardedEdit("ref"), item); !errors.Is(err, ErrQueueReplaced) {
			t.Fatalf("invalid admission: %v", err)
		}
	}
}

func TestForwardedTransferRetiredAfterReply(t *testing.T) {
	for _, code := range []string{"", "queue_full"} {
		t.Run("reply_"+code, func(t *testing.T) {
			db := databasetest.TemporarySQLite(t)
			peer := NewPendingStore(db)
			ctx := t.Context()
			result := make(chan error, 1)
			go func() {
				result <- peer.sendAdmission(ctx, "session", "head", "claim", func() ([]byte, error) { return []byte("temporary"), nil })
			}()
			var edit turnqueueschema.ChatQueueEdit
			waitFor(t, func() bool { return db.Where("session_id = ?", "session").Limit(1).Find(&edit).RowsAffected == 1 })
			ref := edit.ItemIDs[0]
			if data, err := peer.Claims().ReadTransfer(ctx, ref); err != nil || string(data) != "temporary" {
				t.Fatalf("read %q %v", data, err)
			}
			if err := db.Model(&edit).Updates(map[string]any{"done": true, "error_code": code}).Error; err != nil {
				t.Fatal(err)
			}
			if err := <-result; (err == nil) != (code == "") {
				t.Fatal(err)
			}
			if _, err := peer.Claims().ReadTransfer(ctx, ref); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("retired: %v", err)
			}
		})
	}
}

func TestForwardAdmissionNeedsLiveTransferStorage(t *testing.T) {
	ctx := t.Context()
	disabled := NewPendingStore(nil)
	input := admissionKey{"request", "digest"}
	encode := func() ([]byte, error) { return []byte("{}"), nil }
	if err := disabled.sendAdmission(ctx, "session", "head", "claim", encode); !errors.Is(err, ErrPendingSave) {
		t.Fatalf("forward without storage: %v", err)
	}
	if _, err := disabled.acceptForward(forwardedEdit("missing"), input); !errors.Is(err, ErrPendingSave) {
		t.Fatalf("reservation without storage: %v", err)
	}
	cfg := newHarness().config()
	cfg.DecodeAdmission = func([]byte) (*testItem, Admit[*testItem], error) {
		t.Fatal("missing transfer reached decoder")
		return nil, nil, nil
	}
	if err := New(cfg).applyAdmission(ctx, disabled, forwardedEdit("missing"), nil); !errors.Is(err, ErrPendingSave) {
		t.Fatalf("apply without storage: %v", err)
	}
	peer := NewPendingStore(databasetest.TemporarySQLite(t))
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := peer.sendAdmission(canceled, "session", "head", "claim", encode); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled transfer: %v", err)
	}
	if peer.Preparing("session", input.request) {
		t.Fatal("rejected transfer left a reservation")
	}
}
