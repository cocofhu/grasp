package turnqueue

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api"
)

func replayCancel(t *testing.T, p *PendingStore, key, turn, control string, want api.TurnState, failure error) {
	t.Helper()
	state, err := p.CancelTurn(t.Context(), key, turn, control, func() (CancelTarget, error) {
		t.Fatal("retry resolved the current queue instead of reading the original decision")
		return CancelTarget{}, nil
	})
	if state != want || !errors.Is(err, failure) {
		t.Fatalf("replay %s/%s: got %q, %v, want %q, %v", turn, control, state, err, want, failure)
	}
}

func TestCancelTurnPublisherRace(t *testing.T) {
	testServerStores(t, func(t *testing.T, db *gorm.DB) {
		ctx := t.Context()
		first, peer := NewPendingStore(db), NewPendingStore(db)
		// Place a competing commit between the first lookup and the snapshot.
		// The losing reader can see either a stale head or no head at all.
		for _, key := range []string{"stale", "gone"} {
			state, err := first.CancelTurn(ctx, key, "A", "stop", func() (CancelTarget, error) {
				winner, err := peer.CancelTurn(ctx, key, "A", "stop", func() (CancelTarget, error) {
					return CancelTarget{State: api.TurnSucceeded}, nil
				})
				if err != nil || winner != api.TurnSucceeded {
					t.Fatalf("winner: %q %v", winner, err)
				}
				if key == "gone" {
					return CancelTarget{}, ErrQueueReplaced
				}
				return CancelTarget{State: api.TurnActive, StopPreparing: func() error {
					t.Fatal("losing publisher stopped a turn")
					return nil
				}}, nil
			})
			if err != nil || state != api.TurnSucceeded {
				t.Fatalf("%s snapshot replaced the winner: %q %v", key, state, err)
			}
		}
		state, err := peer.CancelTurn(ctx, "stale", "B", "stop", func() (CancelTarget, error) {
			t.Fatal("reused control reached B")
			return CancelTarget{}, nil
		})
		app, ok := errors.AsType[*apperr.Error](err)
		if state != api.TurnUnknown || !ok || app.Status != http.StatusConflict || app.Code != apperr.RequestConflict {
			t.Fatalf("control reused across turns: %q %v", state, err)
		}
		replayCancel(t, first, "stale", "A", "stop", api.TurnSucceeded, nil)
		if err := db.Transaction(func(tx *gorm.DB) error { return DeleteReceipts(tx, "stale") }); err != nil {
			t.Fatal(err)
		}
		replayCancel(t, peer, "gone", "A", "stop", api.TurnSucceeded, nil)
		state, err = first.CancelTurn(ctx, "stale", "B", "stop", func() (CancelTarget, error) {
			return CancelTarget{State: api.TurnAbsent}, nil
		})
		if state != api.TurnAbsent || err != nil {
			t.Fatalf("deleted session retained a binding: %q %v", state, err)
		}
	})
}

func TestCancelTurnPreparingRollback(t *testing.T) {
	testServerStores(t, func(t *testing.T, db *gorm.DB) {
		ctx := t.Context()
		owner, peer := NewPendingStore(db), NewPendingStore(db)
		head := executionHead("preparing")
		if err := owner.Save("chat", head); err != nil {
			t.Fatal(err)
		}
		attempts := 0
		resolve := func() (CancelTarget, error) {
			rows, err := peer.CancelSnapshot(ctx, "chat", "turn")
			if err != nil {
				return CancelTarget{}, err
			}
			writer := peer.WithDiscard(func(context.Context, string, []string) error {
				attempts++
				if attempts == 1 {
					return ErrPendingSave
				}
				return nil
			}).Fenced()
			writer.Expect(rows)
			return CancelTarget{State: api.TurnActive, Claim: claimOf(rows[0].Payload), StopPreparing: func() error {
				return writer.Clear("chat", func(started bool, _ []byte) (bool, error) { return started, nil })
			}}, nil
		}
		state, err := peer.CancelTurn(ctx, "chat", "turn", "failed", resolve)
		if state != api.TurnActive || !errors.Is(err, ErrPendingSave) || !owner.matches("chat", head) {
			t.Fatalf("partial clear: %q %v", state, err)
		}
		if owned, err := owner.StillOwnsTurn("chat", "turn", "preparing"); err != nil || !owned {
			t.Fatalf("rollback lost the activation: %v %v", owned, err)
		}
		replayCancel(t, owner, "chat", "turn", "failed", api.TurnActive, ErrPendingSave)
		state, err = peer.CancelTurn(ctx, "chat", "turn", "fresh", resolve)
		if state != api.TurnActive || err != nil || attempts != 2 || !owner.matches("chat", nil) {
			t.Fatalf("fresh stop: %q %v, attempts=%d", state, err, attempts)
		}
		replayCancel(t, owner, "chat", "turn", "fresh", api.TurnActive, nil)
		replayCancel(t, owner, "chat", "turn", "failed", api.TurnActive, ErrPendingSave)
	})
}

func TestCancelTurnUnconfirmedSave(t *testing.T) {
	testServerStores(t, func(t *testing.T, db *gorm.DB) {
		p := NewPendingStore(db)
		ctx := t.Context()
		lost := errors.New("receipt storage unavailable")
		if err := db.Callback().Update().Before("gorm:update").Register("test:lose_stop_reply", func(tx *gorm.DB) {
			if edit, ok := tx.Statement.Model.(*turnqueueschema.ChatQueueEdit); ok && edit.Done {
				_ = tx.AddError(lost)
			}
		}); err != nil {
			t.Fatal(err)
		}
		calls := 0
		state, err := p.CancelTurn(ctx, "chat", "A", "stop", func() (CancelTarget, error) {
			return CancelTarget{State: api.TurnActive, StopPreparing: func() error {
				calls++
				return nil
			}}, nil
		})
		if state != api.TurnUnknown || !errors.Is(err, lost) || calls != 1 {
			t.Fatalf("unconfirmed stop: %q %v, calls=%d", state, err, calls)
		}
		var row turnqueueschema.ChatQueueEdit
		if err := db.Take(&row).Error; err != nil || !row.Taken || row.Done {
			t.Fatalf("lost in-flight binding: %+v %v", row, err)
		}
		if err := db.Model(&row).UpdateColumn("expires_at", 0).Error; err != nil {
			t.Fatal(err)
		}
		replayCancel(t, NewPendingStore(db), "chat", "A", "stop", api.TurnActive, errEditUnknown)
	})
}

func TestCancelTurnExpirySurvivesEditCleanup(t *testing.T) {
	testServerStores(t, func(t *testing.T, db *gorm.DB) {
		owner, peer := NewPendingStore(db), NewPendingStore(db)
		defer owner.StopEdits()
		queue, _ := forwardQueue(t, owner, nil)
		ctx := t.Context()
		// The publisher disconnects after inserting the edit, before a poll.
		edit, err := peer.createCancel(db, "session", cancelKey("session", "stop"), "first", "stop", func() (CancelTarget, error) {
			return CancelTarget{State: api.TurnActive, Claim: "claim"}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		now, err := databaseMillis(db)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Model(&edit).UpdateColumn("expires_at", now-(48*time.Hour).Milliseconds()).Error; err != nil {
			t.Fatal(err)
		}
		replayCancel(t, peer, "session", "first", "stop", api.TurnActive, ErrEditExpired)
		stop := queue.ServeEdits(owner, "session", "claim", func(item forwardedTurn) string { return item.Claim })
		defer stop()
		if _, err := queue.Enqueue(forwardedTurn{ID: "withdraw"}, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := peer.ForwardEdit(ctx, "session", EditRemove, []string{"withdraw"}, nil); err != nil {
			t.Fatal(err)
		}
		replayCancel(t, owner, "session", "first", "stop", api.TurnActive, ErrEditExpired)
		if active, ok := queue.Active(); !ok || active.ID != "first" || queue.CancelRequested() || queue.Snapshot().Waiting != 0 {
			t.Fatalf("expired stop affected live worker: %+v", queue.Snapshot())
		}
	})
}

// A failed lookup or insert leaves the control free for a retry. Once the
// insert commits, expiry is a final rejection even for a local preparation.
func TestCancelTurnPublicationFailures(t *testing.T) {
	testServerStores(t, checkCancelPublicationFailures)
}

func checkCancelPublicationFailures(t *testing.T, db *gorm.DB) {
	ctx := t.Context()
	p := NewPendingStore(db)
	check := func(ctx context.Context, resolve func() (CancelTarget, error), want api.TurnState, failure error) {
		t.Helper()
		got, err := p.CancelTurn(ctx, "chat", "A", "stop", resolve)
		if got != want || !errors.Is(err, failure) {
			t.Fatalf("got %q %v, want %q %v", got, err, want, failure)
		}
	}
	interrupted, cancel := context.WithCancel(ctx)
	defer cancel()
	check(interrupted, func() (CancelTarget, error) {
		cancel()
		return CancelTarget{State: api.TurnActive, Claim: "worker"}, nil
	}, api.TurnUnknown, context.Canceled)
	check(ctx, func() (CancelTarget, error) {
		_, err := p.CancelSnapshot(interrupted, "chat", "A")
		return CancelTarget{}, err
	}, api.TurnUnknown, context.Canceled)
	check(ctx, func() (CancelTarget, error) {
		return CancelTarget{State: api.TurnActive}, nil
	}, api.TurnUnknown, ErrQueueReplaced)

	rejected := errors.New("edit insert rejected")
	attempts := 0
	if err := db.Callback().Create().Before("gorm:create").Register("test:stop_insert", func(tx *gorm.DB) {
		if edit, ok := tx.Statement.Dest.(*turnqueueschema.ChatQueueEdit); ok {
			attempts++
			if attempts == 1 {
				_ = tx.AddError(rejected)
				return
			}
			// Simulate the deadline passing while the insert waited on a lock.
			edit.ExpiresAt = 0
		}
	}); err != nil {
		t.Fatal(err)
	}
	resolve := func() (CancelTarget, error) {
		return CancelTarget{State: api.TurnActive, StopPreparing: func() error {
			t.Fatal("interrupted preparation without a live receipt")
			return nil
		}}, nil
	}
	check(ctx, resolve, api.TurnUnknown, rejected)
	check(ctx, resolve, api.TurnActive, ErrEditExpired)
	replayCancel(t, NewPendingStore(db), "chat", "A", "stop", api.TurnActive, ErrEditExpired)
}
