//go:build linux || darwin || freebsd

package conversationops

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

// A second controller can itself exit after replacing a previously dispatched
// head. The started bit must stay set even before its pump begins reattachment.
func TestRecoveryAfterSuccessorExitsBeforePump(t *testing.T) {
	const childDB = "GRASP_TEST_RESUME_DB"
	path := os.Getenv(childDB)
	child := path != ""
	open := databasetest.OpenSQLite
	if !child {
		path, open = filepath.Join(t.TempDir(), "resume.db"), databasetest.OpenSQLiteTest
	}
	db, err := open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db) }()
	store := turnqueue.NewPendingStore(db)
	start := time.Unix(1000, 0).UTC()
	var resumed atomic.Int32
	rt := NewRuntime(&sync.Mutex{}, store, RuntimePorts[admissionQueue]{
		ChatReady: func() bool { return true },
		QueueOf:   func(q *admissionQueue) *admissionQueue { return q },
		LoadSession: func(string) (RestoreTarget, error) {
			return RestoreTarget{Status: models.ConversationStatusRunning}, nil
		},
		ResumeStart: func(string, string) (time.Time, error) { return start, nil },
		NewChat: func(id string) *admissionQueue {
			q, _ := NewQueue(id, lang.EN, store, QueueHooks{
				Publish: func(string, map[string]any) {
					if child {
						os.Exit(45) // ClaimSaved has committed, but has not started the pump.
					}
				},
				Execute: func(_ context.Context, turn *Turn) (bool, error) {
					if turn.ID != "input" || !turn.ResumeStartedAt.Equal(start) {
						t.Error("dispatched input must only reconnect")
					}
					resumed.Add(1)
					return false, nil
				},
			})
			return q
		},
	})
	rt.RestoreQueuedTurns()
	if child {
		t.Fatal("successor did not commit")
	}
	payload, err := json.Marshal(Turn{ID: "input", Claim: "original", ResumeStartedAt: start})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save("chat", []turnqueue.PendingTurn{{ID: "input", Started: true, Payload: payload}}); err != nil {
		t.Fatal(err)
	}
	abandonClaim(t, store, "chat", "original")
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestRecoveryAfterSuccessorExitsBeforePump$")
	cmd.Env = append(os.Environ(), childDB+"="+path, "TMPDIR="+t.TempDir())
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 45 {
		t.Fatalf("unexpected successor exit %v: %s", err, out)
	}
	if err := db.Exec("UPDATE chat_executions SET expires_at = 0 WHERE session_id = ?", "chat").Error; err != nil {
		t.Fatal(err)
	}
	head, err := store.ReadQueue(t.Context(), "chat", true)
	if err != nil || len(head) != 1 || !head[0].Started || !isAbandoned(t, store, head[0].Payload) {
		t.Fatalf("lost evidence of successor exit: rows=%d err=%v", len(head), err)
	}
	rt.RestoreQueuedTurns()
	q := rt.Lookup("chat")
	if q == nil {
		t.Fatal("missed successor exit")
	}
	sandboxtest.WaitFor(t, "reconnected", q.Idle)
	rt.RestoreQueuedTurns()
	if resumed.Load() != 1 {
		t.Fatalf("expected one reconnection, got %d", resumed.Load())
	}
}

func TestRecoveryAfterTerminalQueueWriteFailure(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "terminal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db) }()
	store := turnqueue.NewPendingStore(db)
	var executions atomic.Int32
	rt := NewRuntime(&sync.Mutex{}, store, RuntimePorts[admissionQueue]{
		ChatReady: func() bool { return true },
		QueueOf:   func(q *admissionQueue) *admissionQueue { return q },
		LoadSession: func(string) (RestoreTarget, error) {
			return RestoreTarget{Status: models.ConversationStatusRunning}, nil
		},
		Settle: func(string, string, string) (bool, error) { return true, nil },
		NewChat: func(id string) *admissionQueue {
			q, _ := NewQueue(id, lang.EN, store, QueueHooks{
				Publish: func(string, map[string]any) {},
				Execute: func(context.Context, *Turn) (bool, error) {
					executions.Add(1)
					return false, nil
				},
			})
			return q
		},
	})
	rt.RestoreQueuedTurns()
	if err := db.Exec(`CREATE TRIGGER keep_active BEFORE DELETE ON chat_pending_turns
		WHEN OLD.started = 1 BEGIN SELECT RAISE(ABORT, 'temporary failure'); END`).Error; err != nil {
		t.Fatal(err)
	}
	q := rt.Acquire("chat")
	if _, err := q.Enqueue(&Turn{ID: "first", Claim: "one"}, nil); err != nil {
		t.Fatal(err)
	}
	sandboxtest.WaitFor(t, "first worker finished", q.Idle)
	head, err := store.ReadQueue(t.Context(), "chat", true)
	if err != nil || len(head) != 1 || !head[0].Started || !isAbandoned(t, store, head[0].Payload) {
		t.Fatalf("failed queue write left an unclaimed head: rows=%d err=%v", len(head), err)
	}
	if err := db.Exec("DROP TRIGGER keep_active").Error; err != nil {
		t.Fatal(err)
	}
	rt.RestoreQueuedTurns()
	_, claimErr := store.Abandoned(head[0].Payload)
	if pending, err := store.HasPending("chat"); err != nil || pending || !errors.Is(claimErr, sql.ErrNoRows) {
		t.Fatalf("settled head was not retired: pending=%v err=%v", pending, err)
	}
	if _, err := q.Enqueue(&Turn{ID: "second", Claim: "two"}, nil); err != nil {
		t.Fatal(err)
	}
	sandboxtest.WaitFor(t, "follow-up finished", q.Idle)
	if executions.Load() != 2 {
		t.Fatalf("executions=%d", executions.Load())
	}
}
