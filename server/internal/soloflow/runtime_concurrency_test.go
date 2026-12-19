package soloflow

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandboxgw/sandboxtest"
)

func admissionStore(t *testing.T) *chatsession.PendingStore {
	t.Helper()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "admission.db"))
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return chatsession.NewPendingStore(db)
}

type admissionQueue = chatsession.Session[*Turn]

// Pause a slow operation until the other session has committed and read
// its own receipt. Timeouts are only deadlock guards.
func TestIndependentSessionAdmission(t *testing.T) {
	for _, op := range []string{"attachment", "handoff", "worker", "recovery"} {
		t.Run(op, func(t *testing.T) {
			checkIndependentAdmission(t, op)
		})
	}
}

func blockedAdmissionRuntime(pending *chatsession.PendingStore, op string, block func()) *Runtime[admissionQueue] {
	return NewRuntime(&sync.Mutex{}, pending, RuntimePorts[admissionQueue]{
		ChatReady: func() bool { return true },
		QueueOf:   func(q *admissionQueue) *admissionQueue { return q },
		LoadSession: func(id string) (RestoreTarget, error) {
			block()
			return RestoreTarget{Status: models.SoloStatusClosed}, nil
		},
		IngestImages: func(_ context.Context, images []models.PromptImage) ([]models.PromptImage, error) {
			if len(images) > 0 {
				block()
			}
			return images, nil
		},
		NewChat: func(id string) *admissionQueue {
			if op == "worker" && id == "slow" {
				block()
			}
			q, _ := NewQueue(id, lang.EN, pending, QueueHooks{
				Execute: func(context.Context, *Turn) (bool, error) { return false, nil },
				Publish: func(string, map[string]any) {},
			})
			return q
		},
	})
}

func checkIndependentAdmission(t *testing.T, op string) {
	t.Helper()
	pending := admissionStore(t)
	if op == "recovery" {
		if err := pending.Save(PendingSurface, "slow", []chatsession.PendingTurn{{ID: "old", Payload: []byte(`{"ID":"old"}`)}}); err != nil {
			t.Fatal(err)
		}
	}
	entered, proceed := make(chan struct{}), make(chan struct{})
	block := func() { close(entered); <-proceed }
	unblock := sync.OnceFunc(func() { close(proceed) })
	defer unblock()
	rt := blockedAdmissionRuntime(pending, op, block)
	slow := make(chan error, 1)
	go func() {
		var err error
		switch op {
		case "attachment":
			_, err = rt.Enqueue("slow", &Turn{Images: []models.PromptImage{{Data: "eA=="}}})
		case "handoff":
			err = rt.AdmitFirst("slow", &Turn{Text: "task"}, func(save func(context.Context) error) error {
				block()
				return save(t.Context())
			})
		case "worker":
			rt.Acquire("slow")
		case "recovery":
			rt.RestoreQueuedTurns()
		}
		slow <- err
	}()
	select {
	case <-entered:
	case err := <-slow:
		t.Fatalf("slow operation returned before reaching the barrier: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("slow operation never started")
	}
	other := make(chan error, 1)
	go func() { other <- enqueueAndReadReceipt(t.Context(), rt) }()
	select {
	case err := <-other:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Error("unrelated session blocked")
	}
	unblock()
	if err := <-slow; err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"other", "slow"} {
		if q := rt.Lookup(id); q != nil {
			sandboxtest.WaitFor(t, "queue to drain", q.Idle)
		}
		if _, ok := rt.admissions.Get(id); ok {
			t.Errorf("session %s retained an unused admission lock", id)
		}
	}
}

func enqueueAndReadReceipt(ctx context.Context, rt *Runtime[admissionQueue]) error {
	const session, request, digest = "other", "request", "digest"
	_, release, err := rt.BeginSubmission(session, request, digest)
	if err != nil {
		return err
	}
	defer release()
	if _, known, err := rt.LookupReceipt(ctx, session, request, digest); err != nil || known {
		return fmt.Errorf("pending receipt known=%v err=%v", known, err)
	}
	turn := &Turn{ClientMessageID: request, RequestDigest: digest, Text: "independent"}
	if _, err := rt.Enqueue(session, turn); err != nil {
		return err
	}
	if id, known, err := rt.LookupReceipt(ctx, session, request, digest); err != nil || !known || id != turn.ID {
		return fmt.Errorf("receipt %q known=%v err=%v", id, known, err)
	}
	return nil
}

func TestCancellationWinsOverStaleScan(t *testing.T) {
	pending := admissionStore(t)
	rt := NewRuntime(&sync.Mutex{}, pending, RuntimePorts[struct{}]{
		LoadSession: func(id string) (RestoreTarget, error) {
			t.Fatalf("restored canceled session %q", id)
			return RestoreTarget{}, nil
		},
	})
	// Simulate a retry after a failed startup scan. Take its snapshot
	// before cancellation, but publish the result afterwards.
	rt.clearedBeforeScan = make(map[string]bool)
	const id = "canceled"
	if err := pending.Save(PendingSurface, id, []chatsession.PendingTurn{{ID: "turn", Payload: []byte(`{"ID":"turn"}`)}}); err != nil {
		t.Fatal(err)
	}
	rows, keys, err := pending.Load(PendingSurface)
	if err != nil || len(keys) != 1 {
		t.Fatalf("scan: %v %v", keys, err)
	}
	if err := rt.CancelDeferred(id); err != nil {
		t.Fatal(err)
	}
	if !rt.SoloRecoveryPending(id) {
		t.Fatal("opened admission before the scan completed")
	}
	rt.publishScan(keys)
	rt.restoreSession(id, rows[id])
	if rt.SoloRecoveryPending(id) {
		t.Fatal("stale scan resurrected canceled work")
	}
	if _, keys, err := pending.Load(PendingSurface); err != nil || len(keys) != 0 {
		t.Fatalf("pending after cancellation: %v %v", keys, err)
	}
}

func TestRejectedSubmissionReleasesReservation(t *testing.T) {
	rt := NewRuntime(&sync.Mutex{}, admissionStore(t), RuntimePorts[struct{}]{})
	const id = "same"
	_, release, err := rt.BeginSubmission(id, "request", "digest")
	if err != nil {
		t.Fatal(err)
	}
	wait := make(chan error, 1)
	go func() {
		_, done, err := rt.BeginSubmission(id, "request", "digest")
		if done != nil {
			done()
		} else if err == nil {
			err = errors.New("reservation lost after rejection")
		}
		wait <- err
	}()
	release()
	select {
	case err := <-wait:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("retry stuck after rejection")
	}
	if _, ok := rt.admissions.Get(id); ok {
		t.Fatal("retained a reservation after both submissions ended")
	}
}
