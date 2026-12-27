package turnqueue

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
)

// One large receipt and several individually small ones can both overflow a
// MySQL TEXT column. Exercise the server databases through the same store.
func TestActionReceiptCapacity(t *testing.T) {
	t.Setenv("GRASP_TEST_S3", databasetest.S3Server(t).Endpoint)
	testServerStores(t, func(t *testing.T, db *gorm.DB) {
		known := func(id string, n int) ActionEvidence {
			t.Helper()
			raw, err := json.Marshal(map[string]any{"id": int64(9007199254740993), "value": bytes.Repeat([]byte{'x'}, n)})
			if err != nil {
				t.Fatal(err)
			}
			return ActionEvidence{Action: conversationturn.Action{CallID: id, Kind: conversationturn.ActionWrite}, Receipt: raw}
		}
		unknown := ActionEvidence{Action: conversationturn.Action{CallID: "original", Kind: conversationturn.ActionWrite}}
		t.Run("single", func(t *testing.T) {
			calls := []ActionEvidence{unknown, known("large", 96<<10)}
			checkReceiptTakeover(t, db, "single", calls, conversationturn.ReviewContinue)
		})
		t.Run("multiple", func(t *testing.T) {
			calls := []ActionEvidence{known("first", 30<<10), unknown, known("second", 30<<10)}
			checkReceiptTakeover(t, db, "multiple", calls, conversationturn.ReviewCancel)
		})
	})
}

func checkReceiptTakeover(t *testing.T, db *gorm.DB, key string, calls []ActionEvidence, choice conversationturn.ReviewChoice) {
	t.Helper()
	ctx := t.Context()
	writer, after := startReview(t, db, key, key+"-B", key+"-C")
	owner, next := "owner-"+key, "next-"+key
	if err := writer.CheckpointActions(ctx, key, "turn", owner, calls); err != nil {
		t.Fatal(err)
	}
	var size int
	if err := execution(db, key).Select("octet_length(action_state)").Scan(&size).Error; err != nil || size <= 65535 {
		t.Fatal("expected a checkpoint larger than MySQL TEXT", size, err)
	}
	if err := writer.Relinquish(ctx, key, owner); err != nil {
		t.Fatal(err)
	}
	peer := NewPendingStore(db).Fenced()
	defer peer.StopEdits()
	peer.Expect(append(executionHead(owner), after...))
	if err := peer.Save(key, append(executionHead(next), after...)); err != nil {
		t.Fatal(err)
	}
	if epoch, err := peer.ActiveEpoch(ctx, key, "turn", next); err != nil || epoch != 2 {
		t.Fatal("takeover failed", epoch, err)
	}
	if err := writer.CheckpointActions(ctx, key, "turn", owner, nil); !errors.Is(err, ErrQueueReplaced) {
		t.Fatal("stale write", err)
	}
	got, err := peer.ActionEvidenceFor(ctx, key, "turn", next)
	if err != nil || !slices.EqualFunc(got, calls, func(a, b ActionEvidence) bool {
		return a.Action == b.Action && bytes.Equal(a.Receipt, b.Receipt)
	}) {
		t.Fatal("truncated or changed receipt after takeover", err)
	}
	t.Logf("recovered %d bytes with %d intact receipts", size, len(calls)-1)
	if err := peer.Save(key, after); err != nil {
		t.Fatal(err)
	}
	checkReceiptRetirement(t, db, key, after, choice)
}

func checkReceiptRetirement(t *testing.T, db *gorm.DB, key string, after []PendingTurn, choice conversationturn.ReviewChoice) {
	t.Helper()
	ctx := t.Context()
	reader := NewPendingStore(db).Fenced()
	defer reader.StopEdits()
	load := func() turnqueueschema.ChatExecution {
		t.Helper()
		var row turnqueueschema.ChatExecution
		if err := execution(db, key).Take(&row).Error; err != nil {
			t.Fatal(err)
		}
		return row
	}
	missing := conversationturn.Action{CallID: "original", Kind: conversationturn.ActionWrite}
	row := load()
	state, err := decodeActions(row.ActionState)
	if err != nil || row.Claim != nil || row.ReviewID != "turn" || len(state.Calls) != 1 || state.Calls[0].Action != missing || len(state.Calls[0].Receipt) != 0 {
		t.Fatal("retirement did not isolate the unresolved call", err)
	}
	if !slices.Equal(state.Waiters, []string{key + "-B", key + "-C"}) || !reader.matches(key, after) {
		t.Fatal("held queue changed")
	}
	view, err := reader.ActionReview(ctx, key)
	if err != nil || view == nil || view.TurnID != "turn" || view.Waiting != 2 || !slices.Equal(view.Actions, []conversationturn.Action{missing}) {
		t.Fatal("missing or inaccurate review", err)
	}
	if waiting, err := reader.WaitingSessions(); err != nil || slices.Contains(waiting, key) {
		t.Fatal("queue available before review", err)
	}
	if changed, err := reader.DecideReview(ctx, key, "turn", choice, nil); !changed || err != nil {
		t.Fatal("decision rejected", err)
	}
	if choice == conversationturn.ReviewCancel {
		after = nil
	}
	row = load()
	if row.ActionState != "" || row.ReviewID != "" || !reader.matches(key, after) {
		t.Fatal("decision left evidence or changed the wrong waiters")
	}
	if waiting, err := reader.WaitingSessions(); err != nil || slices.Contains(waiting, key) != (choice == conversationturn.ReviewContinue) {
		t.Fatal("wrong runnable queue after review", err)
	}
}
