package solotest

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solo"
	"github.com/cocofhu/grasp/internal/solo/api"
)

func compactionRecords(t *testing.T) *solo.Records {
	t.Helper()
	seed := Seed{
		Sessions: []api.SessionRecord{{ID: "chat", UserID: "alice", Status: statusRunning}, {ID: "other", UserID: "bob", Status: statusRunning}},
		Messages: []api.Message{{ID: "seed", SessionID: "chat", Role: roleUser, Content: "first"}},
	}
	return openSQLiteRecords(t, seed).(sqliteRecords).Records
}

func beginCompact(t *testing.T, records *solo.Records, id string) {
	t.Helper()
	change := api.ContextChange{TurnID: id, Text: "/compact"}
	if _, dispatch, err := records.BeginCompaction(t.Context(), "chat", change, time.Now()); err != nil || !dispatch {
		t.Fatalf("begin %s: dispatch=%t, err=%v", id, dispatch, err)
	}
}

func TestSavedCompactionStatesAfterReconnect(t *testing.T) {
	records := compactionRecords(t)
	ctx := t.Context()
	legacy := api.ContextChange{TurnID: "legacy", Text: "/compact", Pending: models.ContextCommandCompact}
	if err := records.WriteContextChange(ctx, "chat", legacy, time.Now()); err != nil {
		t.Fatal(err)
	}
	// A legacy pending marker has no event. Consuming it must not fabricate one.
	noFiles := func(context.Context, string, string) ([]models.ArtifactAttachment, error) { return nil, nil }
	out := solo.TurnResult{Text: "ok", UsedPreamble: true, Status: models.SoloMessageStatusOK}
	if err := records.SaveTurnResult("chat", "seed", time.Now(), out, noFiles); err != nil {
		t.Fatal(err)
	}
	for id, result := range map[string]solo.Compaction{
		"stopped": {State: solo.CompactCancelled},
		"lost":    {State: solo.CompactUnknown},
		"success": {State: "completed"},
	} {
		beginCompact(t, records, id)
		if err := records.FinishCompaction("chat", id, result); err != nil {
			t.Fatal(err)
		}
	}
	states, err := records.SavedTurnStates(ctx, "chat", []string{"legacy", "stopped", "lost", "success"})
	if err != nil || states["legacy"] != api.TurnSucceeded || states["stopped"] != api.TurnStopped ||
		states["lost"] != api.TurnUnknown || states["success"] != api.TurnSucceeded {
		t.Fatalf("states=%v, err=%v", states, err)
	}
	history, err := records.Messages("chat", "alice")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range history {
		if row.ID == "legacy" && len(row.Events) != 0 {
			t.Fatal("legacy marker acquired a native result")
		}
	}
}

func TestLateCompactionCannotReplaceNewContext(t *testing.T) {
	records := compactionRecords(t)
	beginCompact(t, records, "old")
	change := api.ContextChange{TurnID: "fresh", Text: "/new", Pending: models.ContextCommandNew, NewContext: true}
	if err := records.WriteContextChange(t.Context(), "chat", change, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := records.FinishCompaction("chat", "old", solo.Compaction{State: solo.CompactUnsupported}); err != nil {
		t.Fatal(err)
	}
	session, err := records.Load("chat")
	if err != nil || session.ContextID != "fresh" || session.ContextResetPending != models.ContextCommandNew {
		t.Fatalf("lost newer context: %+v, %v", session, err)
	}
	rows, err := records.Messages("chat", "alice")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.ID != "old" {
			continue
		}
		var ev solo.Compaction
		if len(row.Events) != 1 || json.Unmarshal(row.Events[0], &ev) != nil || ev.State != "superseded" || ev.Revision != 2 {
			t.Fatalf("stale marker: %s", row.Events)
		}
		return
	}
	t.Fatal("missing marker")
}

func TestCompactionRejectsUnrelatedOrMissingSession(t *testing.T) {
	records := compactionRecords(t)
	ctx := t.Context()
	change := api.ContextChange{TurnID: "cmd", Text: "/compact"}
	if _, send, err := records.BeginCompaction(ctx, "missing", change, time.Now()); err == nil || send {
		t.Fatal("dispatched without a session")
	}
	beginCompact(t, records, "cmd")
	for _, id := range []string{"other", "missing"} {
		if err := records.FinishCompaction(id, "cmd", solo.Compaction{State: solo.CompactUnsupported}); err == nil {
			t.Fatalf("accepted an outcome in %s", id)
		}
	}
	if running, err := records.RunningCompaction("chat", "cmd"); err != nil || !running {
		t.Fatalf("original operation changed: running=%t, err=%v", running, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if states, err := records.SavedTurnStates(cancelled, "chat", []string{"cmd"}); !errors.Is(err, context.Canceled) || states != nil {
		t.Fatalf("cancelled read returned %v, %v", states, err)
	}
	if (solo.Compaction{State: "unrecognized"}).NativeOutcome() {
		t.Fatal("unknown wire value accepted as a terminal event")
	}
}
