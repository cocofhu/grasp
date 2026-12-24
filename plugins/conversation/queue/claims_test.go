package turnqueue

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
)

func TestAbandonedClaimDiscovery(t *testing.T) {
	dir := t.TempDir()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(dir, "turns.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db) }()
	store := NewPendingStore(db)
	lost := []byte(`{"Claim":"orphan"}`)
	held := []byte(`{"Claim":"live"}`)
	for id, payload := range map[string][]byte{"owner": held, "lost": lost, "waiting": lost} {
		store := NewPendingStore(db)
		if err := store.Save(id, []PendingTurn{{ID: id, Started: id != "waiting", Payload: payload}}); err != nil {
			t.Fatal(err)
		}
		if id == "lost" {
			if err := store.Relinquish(t.Context(), id, "orphan"); err != nil {
				t.Fatal(err)
			}
		}
	}
	check := func(local string, want ...string) {
		t.Helper()
		got, err := store.AbandonedSessions(func(id string) bool { return id == local })
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v, err=%v", got, want, err)
		}
	}
	check("lost")
	check("", "lost")
	// One offline body must not hide another session's abandoned head
	// in the same discovery batch. Restore it before testing live locks.
	sum := fmt.Sprintf("%x", sha256.Sum256(held))
	file := filepath.Join(dir, "payloads", "sha256", sum[:2], sum)
	if err := os.Rename(file, file+".offline"); err != nil {
		t.Fatal(err)
	}
	found, readErr := store.AbandonedSessions(func(string) bool { return false })
	if readErr != nil || !slices.Equal(found, []string{"lost"}) {
		t.Fatalf("missing sibling head: got %v, err=%v", found, readErr)
	}
	if err := os.Rename(file+".offline", file); err != nil {
		t.Fatal(err)
	}
	check("", "lost")
	for _, tc := range []struct {
		payload []byte
		want    bool
		wantErr bool
	}{{held, false, false}, {lost, true, false}, {[]byte(`{"Claim":"missing"}`), false, true}, {[]byte("{}"), false, true}, {[]byte("{"), false, true}} {
		if got, err := store.Abandoned(tc.payload); (err != nil) != tc.wantErr || got != tc.want {
			t.Fatalf("takeover eligibility for %s = %v, %v", tc.payload, got, err)
		}
	}
	if err := store.Fenced().Clear("owner", nil); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("live claim cleared: %v", err)
	}
	writer := store.Fenced()
	writer.Expect([]PendingTurn{{ID: "lost", Started: true, Payload: lost}})
	if err := writer.Clear("lost", nil); err != nil {
		t.Fatal(err)
	}
	check("")
	var disabled *PendingStore
	if keys, err := disabled.AbandonedSessions(nil); err != nil || keys != nil {
		t.Fatal("disabled store reported abandoned work")
	}
	if ok, err := disabled.Abandoned(lost); err == nil || ok {
		t.Fatal("disabled store authorized recovery")
	}

}

func TestActivationReleasesClaimOnPersistenceRetry(t *testing.T) {
	h := newHarness()
	cfg := h.config()
	var attempts, released atomic.Int32
	cfg.HoldActive = func(*testItem) (func(bool), error) {
		if attempts.Add(1) == 1 {
			return nil, errors.New("temporary claim failure")
		}
		return func(bool) { released.Add(1) }, nil
	}
	cfg.Persist = func(_ *testItem, active bool, _ []*testItem) error {
		if active && attempts.Load() == 2 {
			return errors.New("temporary persistence failure")
		}
		return nil
	}
	q := New(cfg)
	if _, err := q.Enqueue(&testItem{id: "one"}, nil); err != nil {
		t.Fatal(err)
	}
	h.waitIdle(t)
	if attempts.Load() != 3 || released.Load() != 2 || !slices.Equal(h.ran, []string{"one"}) {
		t.Fatalf("attempts=%d released=%d executions=%v", attempts.Load(), released.Load(), h.ran)
	}
}

func TestOwnershipRequiresMatchingActivation(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	store := NewPendingStore(db)
	for _, tc := range []struct {
		payload, claim string
		want           bool
	}{
		{`{"ID":"turn"}`, "", false},
		{`{"ID":"other","Claim":"owner"}`, "owner", false},
		{`{"ID":"turn","Claim":"owner"}`, "old", false},
		{`{"ID":"turn","Claim":"owner"}`, "owner", true},
	} {
		if err := store.Save("chat", []PendingTurn{{ID: "turn", Started: true, Payload: []byte(tc.payload)}}); err != nil {
			t.Fatal(err)
		}
		if owned, err := OwnsTurn(db, "chat", "turn", tc.claim); err != nil || owned != tc.want {
			t.Fatalf("ownership for %s with %q: %v %v", tc.payload, tc.claim, owned, err)
		}
	}
}

// An edit must not overwrite a queue whose payload could not be verified.
// A readable activation claim alone cannot establish ownership after the
// stored reference changes.
func TestUnreadableHeadPreservesQueueUntilRepair(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	store := NewPendingStore(db)
	turns := []PendingTurn{{ID: "turn", Started: true, Payload: []byte(`{"ID":"turn","Claim":"owner"}`)}}
	if err := store.Save("session", turns); err != nil {
		t.Fatal(err)
	}
	original, err := store.ReadQueue(t.Context(), "session", false)
	if err != nil || len(original) != 1 || original[0].PayloadRef == "" {
		t.Fatalf("stored queue: %v %v", original, err)
	}
	setRef := func(ref string) {
		t.Helper()
		if err := db.Exec("UPDATE chat_pending_turns SET payload=? WHERE id=?", ref, "turn").Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, ref := range []string{"invalid", filestore.Prefix + filestore.Bytes + "/" + strings.Repeat("0", 64)} {
		setRef(ref)
		if ok, err := OwnsTurn(db, "session", "turn", "owner"); err != nil || ok {
			t.Fatalf("mismatched ownership: %v %v", ok, err)
		}
		if err := store.Save("session", nil); err == nil {
			t.Fatal("edit overwrote unreadable queue")
		}
		if got, err := store.ReadQueue(t.Context(), "session", false); err != nil || len(got) != 1 || got[0].PayloadRef != ref {
			t.Fatalf("after failed edit: %v %v", got, err)
		}
	}
	setRef(original[0].PayloadRef)
	if got, err := store.ReadQueue(t.Context(), "session", true); err != nil || len(got) != 1 || string(got[0].Payload) != string(turns[0].Payload) {
		t.Fatalf("repaired queue: %v %v", got, err)
	}
	if ok, err := OwnsTurn(db, "session", "turn", "owner"); err != nil || !ok {
		t.Fatalf("restored ownership: %v %v", ok, err)
	}
}

type activationInput struct {
	ID, Claim string
}

// Lose the COMMIT response on activation, then fail only the verification
// reads. The transaction's own locked read must still reach the database.
func activationQueue(t *testing.T, outage func(int32) bool, rollback bool) (*Session[activationInput], *PendingStore, *atomic.Int32) {
	t.Helper()
	db := databasetest.TemporarySQLite(t)
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	store := NewPendingStore(db)
	if err := store.Save("chat", []PendingTurn{{ID: "turn", Payload: []byte(`{"ID":"turn","Claim":"owner"}`)}}); err != nil {
		t.Fatal(err)
	}
	writer := db.Session(&gorm.Session{NewDB: true, Context: t.Context()})
	pool := &lostAckPool{DB: conn, rollback: rollback}
	writer.Statement.ConnPool = pool
	var reads, calls atomic.Int32
	if err := writer.Callback().Query().Before("gorm:query").Register("test:activation_disconnect", func(tx *gorm.DB) {
		// Only fail post-commit verification, not preflight reference reads.
		if tx.Statement.ConnPool == pool && len(tx.Statement.Selects) == 0 && outage != nil && outage(reads.Add(1)) {
			_ = tx.AddError(errors.New("verification read unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	fenced := NewPendingStore(writer).Fenced()
	saved, err := store.ReadQueue(t.Context(), "chat", true)
	if err != nil {
		t.Fatal(err)
	}
	fenced.Expect(saved)
	queue := New(Config[activationInput]{
		View:    func(q activationInput) ItemView { return ItemView{ID: q.ID} },
		Execute: func(context.Context, activationInput) (bool, error) { calls.Add(1); return false, nil },
		Publish: func(string, map[string]any) {},
		HoldActive: func(q activationInput) (func(bool), error) {
			return func(retire bool) {
				if !retire {
					_ = fenced.Relinquish(t.Context(), "chat", q.Claim)
				}
			}, nil
		},
		Persist: Persister(fenced, "chat", func(q activationInput) string { return q.ID }),
	})
	return queue, store, &calls
}

func TestActivationAfterLostCommitResponse(t *testing.T) {
	for _, failures := range []int{1, 100} {
		t.Run(fmt.Sprintf("failed_reads_%d", failures), func(t *testing.T) {
			queue, store, calls := activationQueue(t, func(n int32) bool { return int(n) <= failures }, false)
			queue.Restore([]activationInput{{ID: "turn", Claim: "owner"}})
			waitFor(t, queue.Idle)
			rows, err := store.ReadQueue(t.Context(), "chat", true)
			if err != nil {
				t.Fatal(err)
			}
			if failures == 1 {
				if calls.Load() != 1 || len(rows) != 0 {
					t.Fatalf("calls=%d remaining=%d", calls.Load(), len(rows))
				}
			} else {
				if calls.Load() != 0 || len(rows) != 1 || !rows[0].Started {
					t.Fatalf("unverified activation executed or lost: calls=%d rows=%v", calls.Load(), rows)
				}
				if ok, err := store.Abandoned(rows[0].Payload); err != nil || !ok {
					t.Fatalf("recovery blocked: abandoned=%v err=%v", ok, err)
				}
				if err := store.Clear("chat", nil); err != nil {
					t.Fatal(err)
				}
			}
			if expired, err := store.Abandoned([]byte(`{"Claim":"owner"}`)); expired || !errors.Is(err, ErrClaimMissing) || !errors.Is(err, sql.ErrNoRows) {
				t.Fatalf("unexpected retired claim: expired=%v err=%v", expired, err)
			}
		})
	}
}

func TestUnpublishedActivationRetiresOnlyItsOwnClaim(t *testing.T) {
	queue, store, _ := activationQueue(t, nil, true)
	state := persistState[activationInput]{active: activationInput{ID: "turn", Claim: "owner"}, hasActive: true}
	if err := queue.persistClaimed(state); err == nil || errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("rollback not recognized: %v", err)
	}
	if _, err := store.Abandoned([]byte(`{"Claim":"owner"}`)); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("rolled back activation leaked claim: %v", err)
	}
	if err := store.Save("chat", []PendingTurn{{ID: "turn", Started: true, Payload: []byte(`{"ID":"turn","Claim":"peer"}`)}}); err != nil {
		t.Fatal(err)
	}
	if err := queue.persistClaimed(state); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("stale activation: %v", err)
	}
	if abandoned, err := store.Abandoned([]byte(`{"Claim":"peer"}`)); err != nil || abandoned {
		t.Fatalf("peer claim was retired: %v %v", abandoned, err)
	}
}

func TestUnverifiedAppendKeepsPublishedActivationRecoverable(t *testing.T) {
	queue, store, _ := activationQueue(t, func(n int32) bool { return n > 1 }, false)
	state := persistState[activationInput]{active: activationInput{ID: "turn", Claim: "owner"}, hasActive: true}
	if err := queue.persistClaimed(state); err != nil {
		t.Fatal(err)
	}
	state.pending = []activationInput{{ID: "second", Claim: "waiting"}}
	if err := queue.persistClaimed(state); !errors.Is(err, errCommitUnverified) {
		t.Fatalf("expected unverified append, got %v", err)
	}
	// The terminal edit cannot clear the waiter that committed unseen.
	if err := queue.persistClaimed(persistState[activationInput]{}); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("stale terminal edit: %v", err)
	}
	if err := queue.persistClaimed(state); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("stale checkpoint: %v", err)
	}
	saved, err := store.ReadQueue(t.Context(), "chat", true)
	if err != nil || len(saved) != 2 || !saved[0].Started || saved[1].ID != "second" {
		t.Fatalf("lost durable snapshot: %v %v", saved, err)
	}
	if abandoned, err := store.Abandoned(saved[0].Payload); err != nil || !abandoned {
		t.Fatalf("cannot recover after uncertain append: %v %v", abandoned, err)
	}
}
