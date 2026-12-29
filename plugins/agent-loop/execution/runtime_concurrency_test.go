package conversationops

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

func admissionStore(t *testing.T) *turnqueue.PendingStore {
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
	return turnqueue.NewPendingStore(db)
}

type admissionQueue = turnqueue.Session[*Turn]

func TestForwardedAdmissionOnlyDiscardsRejectedAttachments(t *testing.T) {
	rt := &Runtime[admissionQueue]{pending: admissionStore(t)}
	for _, tc := range []struct {
		code    apperr.Code
		status  int
		discard bool
	}{
		{conversationcodes.SessionBusy, http.StatusConflict, true},
		{conversationcodes.WorkspaceRecovering, http.StatusConflict, true},
		{conversationcodes.SessionRecovering, http.StatusServiceUnavailable, false},
	} {
		turn := &Turn{ClientMessageID: "request", AdmissionClaim: "owner", RequestDigest: "digest"}
		failure := apperr.New(tc.status, tc.code, "peer reply", nil)
		discarded := false
		_, err := rt.resolveAdmissionError("chat", turn, 0, failure, func() { discarded = true })
		if !apperr.IsCode(err, tc.code) || discarded != tc.discard {
			t.Errorf("%s: discarded=%v returned=%v", tc.code, discarded, err)
		}
	}
}

// Pause a slow operation until the other session has committed and read
// its own receipt. Timeouts are only deadlock guards.
func TestIndependentSessionAdmission(t *testing.T) {
	for _, op := range []string{"attachment", "admission", "worker", "recovery"} {
		t.Run(op, func(t *testing.T) {
			checkIndependentAdmission(t, op)
		})
	}
}

func blockedAdmissionRuntime(pending *turnqueue.PendingStore, op string, block func()) *Runtime[admissionQueue] {
	var checking atomic.Bool
	return NewRuntime(&sync.Mutex{}, pending, RuntimePorts[admissionQueue]{
		ChatReady: func() bool {
			if op == "admission" && checking.CompareAndSwap(false, true) {
				block()
			}
			return true
		},
		QueueOf: func(q *admissionQueue) *admissionQueue { return q },
		LoadSession: func(id string) (RestoreTarget, error) {
			block()
			return RestoreTarget{Status: sessionstate.Closed}, nil
		},
		IngestImages: func(_ context.Context, images []blob.PromptImage) ([]blob.PromptImage, error) {
			if len(images) > 0 {
				block()
			}
			return images, nil
		},
		NewChat: func(id string) *admissionQueue {
			if op == "worker" && id == "slow" {
				block()
			}
			q, _ := NewQueue(id, pending, QueueHooks{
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
		if err := pending.Save("slow", []turnqueue.PendingTurn{{ID: "old", Payload: []byte(`{"ID":"old"}`)}}); err != nil {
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
			_, err = rt.Enqueue("slow", &Turn{Images: []blob.PromptImage{{Data: "eA=="}}})
		case "admission":
			_, err = rt.Enqueue("slow", &Turn{Text: "task"})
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

func TestRetiredCancelAcknowledgesOnlyAnEmptyQueue(t *testing.T) {
	pending := admissionStore(t)
	rt := NewRuntime(&sync.Mutex{}, pending, RuntimePorts[struct{}]{})
	const id = "retired"
	if err := rt.checkRetiredCancel(id); err != nil {
		t.Fatalf("completed turn: %v", err)
	}
	if err := pending.Save(id, []turnqueue.PendingTurn{{ID: "successor", Payload: []byte(`{"ID":"successor"}`)}}); err != nil {
		t.Fatal(err)
	}
	if err := rt.checkRetiredCancel(id); err == nil {
		t.Fatal("acknowledged a stale cancel with work pending")
	}
	rows, err := pending.ReadQueue(t.Context(), id, true)
	if err != nil || len(rows) != 1 || rows[0].ID != "successor" {
		t.Fatalf("successor was modified: %+v %v", rows, err)
	}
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
	if err := pending.Save(id, []turnqueue.PendingTurn{{ID: "turn", Payload: []byte(`{"ID":"turn"}`)}}); err != nil {
		t.Fatal(err)
	}
	rows, keys, err := pending.Load()
	if err != nil || len(keys) != 1 {
		t.Fatalf("scan: %v %v", keys, err)
	}
	if err := rt.StopClosing(id, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if !rt.ConversationRecoveryPending(id) {
		t.Fatal("opened admission before the scan completed")
	}
	rt.publishScan(keys)
	rt.restoreSession(id, rows[id])
	if rt.ConversationRecoveryPending(id) {
		t.Fatal("stale scan resurrected canceled work")
	}
	if _, keys, err := pending.Load(); err != nil || len(keys) != 0 {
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
