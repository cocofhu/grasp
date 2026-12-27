package turnqueue

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
)

func TestActionReviewIsolation(t *testing.T) {
	t.Setenv("GRASP_TEST_S3", databasetest.S3Server(t).Endpoint)
	testServerStores(t, checkActionReviewIsolation)
}

func checkActionReviewIsolation(t *testing.T, db *gorm.DB) {
	t.Helper()
	const key = "chat"
	ctx := t.Context()
	store := NewPendingStore(db)
	defer store.StopEdits()
	hold := func(id string) {
		t.Helper()
		writer := store.Fenced()
		turns := append(executionHead("controller"), PendingTurn{ID: id + "-next", Payload: []byte(`{"text":"held"}`)})
		turns[0].ID = id
		if err := writer.Save(key, turns); err != nil {
			t.Fatal(err)
		}
		calls := []ActionEvidence{
			{Action: conversationturn.Action{CallID: "known", Kind: conversationturn.ActionSend}, Receipt: []byte(`{"result":"ok"}`)},
			{Action: conversationturn.Action{CallID: "unknown", Kind: conversationturn.ActionPublish}},
		}
		if err := writer.CheckpointActions(ctx, key, id, "controller", calls); err != nil {
			t.Fatal(err)
		}
		if err := writer.Save(key, turns[1:]); err != nil {
			t.Fatal(err)
		}
		if err := writer.CheckpointActions(ctx, key, id, "controller", nil); !errors.Is(err, ErrQueueReplaced) {
			t.Fatalf("late checkpoint: %v", err)
		}
	}
	assertHold := func(id string) {
		t.Helper()
		review, err := store.ActionReview(ctx, key)
		if err != nil || review == nil || review.TurnID != id || review.Waiting != 1 || len(review.Actions) != 1 || review.Actions[0].CallID != "unknown" {
			t.Fatalf("wrong hold: %+v err=%v", review, err)
		}
		rows, err := store.ReadQueue(ctx, key, false)
		if err != nil || len(rows) != 1 || rows[0].ID != id+"-next" || rows[0].Started {
			t.Fatalf("wrong waiter: %+v err=%v", rows, err)
		}
	}
	hold("first")
	failure := errors.New("input store unavailable")
	broken := store.WithDiscard(func(context.Context, string, []string) error { return failure })
	if ok, err := broken.DecideReview(ctx, key, "first", conversationturn.ReviewCancel, nil); ok || !errors.Is(err, failure) {
		t.Fatal("failed discard", ok, err)
	}
	assertHold("first")
	if ok, err := store.DecideReview(ctx, key, "first", conversationturn.ReviewCancel, nil); !ok || err != nil {
		t.Fatal("discard", ok, err)
	}
	hold("second")
	for _, choice := range []conversationturn.ReviewChoice{conversationturn.ReviewContinue, conversationturn.ReviewCancel} {
		if ok, err := store.DecideReview(ctx, key, "first", choice, nil); ok || err != nil {
			t.Fatal("stale decision", ok, err)
		}
	}
	assertHold("second")
}
