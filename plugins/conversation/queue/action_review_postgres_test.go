package turnqueue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func TestActionReviewPostgres(t *testing.T) {
	t.Setenv("GRASP_TEST_S3", databasetest.S3Server(t).Endpoint)
	cfg := config.DatabaseConfig{Driver: config.DatabaseDriverPostgres, DSN: databasetest.PostgresDSN(t)}
	db, err := databasetest.OpenWithFiles(cfg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	t.Run("empty FIFO", func(t *testing.T) { reviewEmptyQueue(t, db) })
	t.Run("mismatched waiters", func(t *testing.T) { reviewWrongQueue(t, db) })
	t.Run("damaged checkpoint", func(t *testing.T) { reviewBadEvidence(t, db) })
	t.Run("publication retry", func(t *testing.T) { reviewPublication(t, db) })
	t.Run("selective recovery", func(t *testing.T) { reviewDiscovery(t, db) })
}

func startReview(t *testing.T, db *gorm.DB, key string, ids ...string) (*PendingStore, []PendingTurn) {
	t.Helper()
	writer := NewPendingStore(db).Fenced()
	t.Cleanup(writer.StopEdits)
	items := executionHead("owner-" + key)
	for _, id := range ids {
		items = append(items, PendingTurn{ID: id, Payload: []byte(id)})
	}
	if err := writer.Save(key, items); err != nil {
		t.Fatal(err)
	}
	call := conversationturn.Action{CallID: "original", Kind: conversationturn.ActionWrite}
	if err := writer.CheckpointActions(t.Context(), key, "turn", "owner-"+key, []ActionEvidence{{Action: call}}); err != nil {
		t.Fatal(err)
	}
	return writer, items[1:]
}

func reviewEmptyQueue(t *testing.T, db *gorm.DB) {
	const key = "empty"
	ctx := t.Context()
	writer, empty := startReview(t, db, key)
	if err := writer.Save(key, empty); err != nil {
		t.Fatal(err)
	}
	if review, err := writer.ActionReview(ctx, key); err != nil || review == nil || review.Waiting != 0 || review.TurnID != "turn" || !slices.Equal(review.Actions, []conversationturn.Action{{CallID: "original", Kind: conversationturn.ActionWrite}}) {
		t.Fatalf("missing zero-waiter review: %+v %v", review, err)
	}
	peer := NewPendingStore(db).Fenced()
	defer peer.StopEdits()
	if busy, err := peer.HasUnfinishedWork([]string{"neighbor", key}); err != nil || !busy {
		t.Fatal("a review without followers must protect the workspace", busy, err)
	}
	if busy, err := peer.HasUnfinishedWork([]string{"neighbor"}); err != nil || busy {
		t.Fatal("review escaped its project", busy, err)
	}
	next := []PendingTurn{{ID: "future", Payload: []byte("future")}}
	if err := peer.Save(key, next); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("admission bypassed hold: %v", err)
	}
	if err := peer.Save(key, executionHead("other")); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("dispatch bypassed hold: %v", err)
	}
	if ok, err := peer.DecideReview(ctx, key, "turn", conversationturn.ReviewChoice("other"), nil); ok || !errors.Is(err, ErrQueueReplaced) {
		t.Fatal("invalid choice", ok, err)
	}
	failure := errors.New("ownership unavailable")
	guard := func(context.Context) error { return failure }
	if ok, err := peer.DecideReview(ctx, key, "turn", conversationturn.ReviewCancel, guard); ok || !errors.Is(err, failure) {
		t.Fatal("guard failure", ok, err)
	}
	checked := peer.WithDiscard(func(context.Context, string, []string) error { return errors.New("discard on empty queue") })
	if ok, err := checked.DecideReview(ctx, key, "turn", conversationturn.ReviewCancel, nil); !ok || err != nil {
		t.Fatal("retry", ok, err)
	}
	if busy, err := writer.HasUnfinishedWork([]string{key}); err != nil || busy {
		t.Fatal("settled review kept the workspace busy", busy, err)
	}
	if err := peer.Save(key, next); err != nil {
		t.Fatal(err)
	}
	if ok, err := writer.DecideReview(ctx, key, "turn", conversationturn.ReviewCancel, nil); ok || err != nil {
		t.Fatal("late cancel", ok, err)
	}
	if !peer.matches(key, next) {
		t.Fatal("late cancellation affected a new admission")
	}
}

func reviewWrongQueue(t *testing.T, db *gorm.DB) {
	const key = "changed"
	writer, waiters := startReview(t, db, key, "B", "C")
	if err := writer.Save(key, waiters); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	var row turnqueueschema.ChatExecution
	if err := execution(db, key).Take(&row).Error; err != nil {
		t.Fatal(err)
	}
	set := func(raw string) {
		t.Helper()
		if err := execution(db, key).UpdateColumn("action_state", raw).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, raw := range []string{
		`{"calls":[],"waiters":["B","C"]}`,
		`{"calls":[{"callId":"original","kind":"write"}],"waiters":["B"]}`,
		`{"calls":[{"callId":"original","kind":"write"}],"waiters":["C","B"]}`,
	} {
		set(raw)
		for _, choice := range []conversationturn.ReviewChoice{conversationturn.ReviewCancel, conversationturn.ReviewContinue} {
			ok, err := writer.DecideReview(ctx, key, "turn", choice, nil)
			if ok || !errors.Is(err, ErrQueueReplaced) || !writer.matches(key, waiters) {
				t.Fatalf("changed FIFO accepted %s: %t %v", raw, ok, err)
			}
		}
	}
	set("{")
	if review, err := writer.ActionReview(ctx, key); err == nil || review != nil {
		t.Fatal("invalid projection", review, err)
	}
	if ok, err := writer.DecideReview(ctx, key, "turn", conversationturn.ReviewContinue, nil); ok || err == nil {
		t.Fatal("bad evidence released FIFO", ok, err)
	}
	set(row.ActionState)
	if ok, err := writer.DecideReview(ctx, key, "turn", conversationturn.ReviewContinue, nil); !ok || err != nil || !writer.matches(key, waiters) {
		t.Fatal("continue retry", ok, err)
	}
}

func reviewBadEvidence(t *testing.T, db *gorm.DB) {
	const key = "retry"
	writer, waiters := startReview(t, db, key, "held")
	ctx := t.Context()
	read := func(claim string) ([]ActionEvidence, error) { return writer.ActionEvidenceFor(ctx, key, "turn", claim) }
	if _, err := read("expired"); !errors.Is(err, ErrQueueReplaced) {
		t.Fatal("wrong claim", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := writer.ActionEvidenceFor(cancelled, key, "turn", "owner-retry"); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled read", err)
	}
	if err := writer.CheckpointActions(ctx, key, "turn", "owner-retry", []ActionEvidence{{Receipt: []byte("{")}}); err == nil {
		t.Fatal("malformed receipt accepted")
	}
	before, err := read("owner-retry")
	if err != nil || len(before) != 1 || before[0].CallID != "original" || len(before[0].Receipt) != 0 {
		t.Fatalf("bad checkpoint replaced evidence: %+v %v", before, err)
	}
	if err := execution(db, key).UpdateColumn("action_state", "{").Error; err != nil {
		t.Fatal(err)
	}
	if err := writer.Save(key, waiters); err == nil {
		t.Fatal("retired corrupted evidence")
	}
	if err := writer.CheckpointActions(ctx, key, "turn", "owner-retry", before); err != nil {
		t.Fatal(err)
	}
	if err := writer.Save(key, waiters); err != nil {
		t.Fatal(err)
	}
	if review, err := writer.ActionReview(ctx, key); err != nil || review == nil || review.Waiting != 1 || !writer.matches(key, waiters) {
		t.Fatalf("retry lost hold: %+v %v", review, err)
	}
	if review, err := (*PendingStore)(nil).ActionReview(ctx, key); err != nil || review != nil {
		t.Fatal("disabled store", review, err)
	}
}

// A subscriber must never see an action at a cursor that its replacement
// cannot account for. A rejected checkpoint leaves the position available.
func reviewPublication(t *testing.T, db *gorm.DB) {
	const key = "journal"
	writer, empty := startReview(t, db, key)
	stream := NewStream(8)
	stream.Bind(writer, key)
	stream.Session(EventTurnBegin, nil, KeepBegin)
	before := stream.LastSeq()
	raw := json.RawMessage(`{"rawInput":"private"}`)
	safe := json.RawMessage(`{"toolCallId":"original"}`)
	stream.PrepareAcp(func(context.Context, json.RawMessage) (json.RawMessage, error) {
		return nil, errors.New("checkpoint unavailable")
	})
	if stream.PublishAcp(raw, 1) || stream.LastSeq() != before {
		t.Fatal("published without a checkpoint")
	}
	stream.PrepareAcp(func(_ context.Context, body json.RawMessage) (json.RawMessage, error) {
		if !bytes.Equal(raw, body) {
			t.Fatal("wrong retry body")
		}
		return safe, nil
	})
	if !stream.PublishAcp(raw, 1) || stream.LastSeq() != before+1 {
		t.Fatal("failed to publish retry")
	}
	stream.PrepareAcp(nil)
	replica := NewStream(8)
	replica.Bind(NewPendingStore(db).Fenced(), key)
	if err := replica.CatchUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	frames, stop := replica.Subscribe(func() (map[string]any, bool) { return nil, true }, before)
	defer stop()
	if len(frames) != 2 {
		t.Fatalf("snapshot plus one projected frame expected, got %d", len(frames))
	}
	<-frames
	if ev := <-frames; ev.Type != FrameAcp || !bytes.Equal(ev.Data, safe) || ev.Seq != before+1 {
		t.Fatalf("unsafe retry: %+v", ev)
	}
	if err := writer.Save(key, empty); err != nil {
		t.Fatal(err)
	}
}

func reviewDiscovery(t *testing.T, db *gorm.DB) {
	const key = "held-for-review"
	writer, waiters := startReview(t, db, key, "next-1", "next-2")
	if err := writer.Save(key, waiters); err != nil {
		t.Fatal(err)
	}
	peer := NewPendingStore(db)
	defer peer.StopEdits()
	other := peer.Fenced()
	if err := other.Save("independent", []PendingTurn{{ID: "free", Payload: []byte("free")}}); err != nil {
		t.Fatal(err)
	}
	assertReady := func(ready bool) {
		t.Helper()
		for _, read := range []func() ([]string, error){peer.PendingSessions, peer.WaitingSessions} {
			keys, err := read()
			if err != nil || slices.Contains(keys, key) != ready || !slices.Contains(keys, "independent") {
				t.Fatalf("discovery ready=%t: keys=%v err=%v", ready, keys, err)
			}
		}
		if has, err := peer.HasPending(key); err != nil || !has || !peer.matches(key, waiters) {
			t.Fatalf("lost retained work: %t %v", has, err)
		}
	}
	assertReady(false)
	if ok, err := peer.DecideReview(t.Context(), key, "turn", conversationturn.ReviewContinue, nil); err != nil || !ok {
		t.Fatal("release", ok, err)
	}
	assertReady(true)
	if view, err := writer.ActionReview(t.Context(), key); err != nil || view != nil {
		t.Fatal("stale review", view, err)
	}
}
