package conversationops

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
)

func TestMessageReceiptAcrossReplays(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "receipt.db"))
	if err != nil {
		t.Fatal(err)
	}
	pending := turnqueue.NewPendingStore(db)
	type queue = turnqueue.Session[*Turn]
	var executions atomic.Int32
	done := make(chan string, 4)
	rt := NewRuntime(&sync.Mutex{}, pending, RuntimePorts[queue]{
		ChatReady:    func() bool { return true },
		IngestImages: func(_ context.Context, images []models.PromptImage) ([]models.PromptImage, error) { return images, nil },
		QueueOf:      func(q *queue) *queue { return q },
		NewChat: func(id string) *queue {
			q, _ := NewQueue(id, lang.EN, pending, QueueHooks{Execute: func(_ context.Context, turn *Turn) (bool, error) {
				executions.Add(1)
				done <- turn.Text
				return false, nil
			}, Publish: func(string, map[string]any) {}})
			return q
		},
	})
	const requestID = "c0613e7d-49fd-4f86-9ab9-6948a0a60214"
	const message = "    run once  \n"
	submitter := Submitter{
		PrepareCommand: func(_ string, turn *Turn, refs bool) error { return PrepareCommand(turn, refs, nil) },
		Enqueue:        rt.Enqueue,
	}
	if _, err := submitter.Send(SubmitTarget{ID: "s1"}, &Turn{Text: "   \n"}, nil); err == nil {
		t.Fatal("accepted a blank message")
	}
	send := func(id, text string) string {
		turn := &Turn{ClientMessageID: requestID, Text: text}
		if _, e := submitter.Send(SubmitTarget{ID: id}, turn, nil); e != nil {
			t.Error(e)
		}
		return turn.ID
	}
	ids := make(chan string, 8)
	var wg sync.WaitGroup
	for range cap(ids) {
		wg.Go(func() { ids <- send("s1", message) })
	}
	wg.Wait()
	close(ids)
	first := <-ids
	if first == "" {
		t.Fatal("not admitted")
	}
	for id := range ids {
		if id != first {
			t.Fatalf("duplicate receipt %s %s", first, id)
		}
	}
	if _, err := rt.Enqueue("s1", &Turn{ClientMessageID: requestID, Text: "run once"}); err == nil {
		t.Fatal("reused request with different content")
	}
	if second := send("s2", message); second == first {
		t.Fatal("receipt leaked across sessions")
	}
	for range 2 {
		select {
		case text := <-done:
			if text != message {
				t.Fatalf("got prompt %q, want %q", text, message)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("turn not executed")
		}
	}
	if executions.Load() != 2 {
		t.Fatalf("executions %d", executions.Load())
	}
	restored := turnqueue.NewPendingStore(db)
	for _, tt := range []struct{ id, want string }{{"s1", first}, {"s3", ""}} {
		accepted, e := restored.Receipt(t.Context(), tt.id, requestID, "")
		if e != nil || accepted != tt.want {
			t.Fatalf("receipt %q: %v", accepted, e)
		}
	}
}

func TestPeerCommitsSteerAfterLastReceiptRead(t *testing.T) {
	pending := admissionStore(t)
	ctx := t.Context()
	retry := &Turn{ClientMessageID: "request", RequestDigest: "digest", Text: "follow up"}
	// Let the peer finish between the last receipt read and the FIFO insert.
	rt := blockedAdmissionRuntime(pending, "worker", func() {
		peer := turnqueue.PendingTurn{ID: "original", RequestID: retry.ClientMessageID, Digest: retry.RequestDigest, Payload: []byte("{}")}
		if err := pending.Save("slow", []turnqueue.PendingTurn{peer}); err != nil {
			t.Fatal(err)
		}
		if err := pending.Save("slow", nil); err != nil {
			t.Fatal(err)
		}
		if err := pending.SaveSteerReceipt(ctx, "slow", peer.RequestID, peer.ID, turnqueue.SteerOutcomeJoined); err != nil {
			t.Fatal(err)
		}
	})
	if _, err := rt.Enqueue("slow", retry); err != nil || !retry.ReceiptReplay || retry.ID != "original" {
		t.Fatalf("retry id=%q replay=%v error=%v", retry.ID, retry.ReceiptReplay, err)
	}
	if err := pending.SaveSteerReceipt(ctx, "slow", retry.ClientMessageID, retry.ID, turnqueue.SteerOutcomeNext); err == nil {
		t.Fatal("overwrote the original steer decision")
	}
	got, err := pending.WaitSteerReceipt(ctx, "slow", retry.ClientMessageID, retry.ID)
	if err != nil || got != turnqueue.SteerOutcomeJoined {
		t.Fatalf("original decision=%q error=%v", got, err)
	}
}

func TestReceiptIsAtomicWithQueue(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "atomic.db"))
	if err != nil {
		t.Fatal(err)
	}
	p := turnqueue.NewPendingStore(db)
	attempt := turnqueue.PendingTurn{ID: "turn", RequestID: "a", Digest: "test", Payload: []byte("{}")}
	if err := p.Save("s1", []turnqueue.PendingTurn{attempt}); err != nil {
		t.Fatal(err)
	}
	// Deliberately collide on the queue row after the new receipt insert.
	if err := p.Save("s2", []turnqueue.PendingTurn{attempt}); err == nil {
		t.Fatal("expected collision")
	}
	if id, err := p.Receipt(t.Context(), "s2", "a", "test"); id != "" || err != nil {
		t.Fatalf("partial commit %q %v", id, err)
	}
	if err := p.Save("s1", nil); err != nil {
		t.Fatal(err)
	}
	if id, err := p.Receipt(t.Context(), "s1", "a", "test"); id != "turn" || err != nil {
		t.Fatal("receipt lost after queue drained")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e := p.Receipt(ctx, "s1", "a", "test"); !errors.Is(e, context.Canceled) {
		t.Fatalf("returned absence for unknown state: %v", e)
	}
}

func TestInlineSteerRequiresTheOriginalActivation(t *testing.T) {
	active := &Turn{ID: "same-turn", Claim: "original"}
	input := &Turn{InlineSteer: true}
	if err := input.checkAdmissionOrder(active, true, nil); err != nil {
		t.Fatal(err)
	}
	guard := steerGuard(&turnqueue.SteerAdmission{Claim: input.AdmissionClaim})
	if guard == nil || guard(active, true) != nil {
		t.Fatal("inline input lost its original activation")
	}
	recovered := &Turn{ID: active.ID, Claim: "new"}
	if err := guard(recovered, true); !errors.Is(err, turnqueue.ErrQueueReplaced) {
		t.Fatalf("retired steer followed a takeover: %v", err)
	}
	if steerGuard(nil) != nil {
		t.Fatal("a standalone queue action inherited a steer claim")
	}
}
