package store_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solo/api"
	"github.com/cocofhu/grasp/internal/solo/internal/store"
)

func projectRecords(t *testing.T) *store.Records {
	t.Helper()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "project.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range []struct{ id, user, project, space string }{{"a", "u", "project", "parent"}, {"b", "u", "project", "parent"}, {"c", "u", "project", "child"}, {"other", "v", "project", "foreign"}, {"unrelated", "u", "another", "outside"}} {
		row := models.SoloSession{ID: entry.id, UserID: entry.user, Status: models.SoloStatusRunning, ProjectID: entry.project, SpaceID: entry.space, WorkDir: "/workspace/" + entry.space, SandboxID: 7, Repos: []models.SessionRepo{{}}}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	return store.NewRecords(db)
}

func TestVisitOnlyDistinctOwnedCheckouts(t *testing.T) {
	r := projectRecords(t)
	seen := map[string]int{}
	if err := r.VisitWorkspaces(t.Context(), 7, "project", "u", func(space, dir string, repos []models.SessionRepo) error {
		if dir != "/workspace/"+space || len(repos) != 1 {
			t.Errorf("incomplete checkout %s", space)
		}
		seen[space]++
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if seen["child"] != 1 || seen["parent"] != 1 || len(seen) != 2 {
		t.Fatalf("wrong capture scope: %v", seen)
	}
	failure := errors.New("capture failed")
	fail := func(string, string, []models.SessionRepo) error { return failure }
	if err := r.VisitWorkspaces(t.Context(), 7, "project", "u", fail); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := r.VisitWorkspaces(ctx, 7, "project", "u", fail); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled: %v", err)
	}
}

func TestContextMarkerAndNativeResetAreAtomic(t *testing.T) {
	r := projectRecords(t)
	ctx := t.Context()
	change := api.ContextChange{TurnID: "new-context", NewContext: true, Pending: models.ContextCommandNew, Text: "reset"}
	if err := r.WriteContextChange(ctx, "a", change, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := r.WriteContextChange(ctx, "b", change, time.Now()); err == nil {
		t.Fatal("duplicate transcript ID committed")
	}
	if err := r.WriteContextChange(ctx, "missing", change, time.Now()); err == nil {
		t.Fatal("changed absent session")
	}
	peer, err := r.ChatBinding(ctx, "b")
	if err != nil || peer.ContextResetPending != "" {
		t.Fatal("peer reset despite failed transcript write", err)
	}
	compact := api.ContextChange{TurnID: "compact", Pending: models.ContextCommandCompact}
	if err := r.WriteContextChange(ctx, "a", compact, time.Now()); err != nil {
		t.Fatal(err)
	}
	rows, err := r.Messages("a", "u")
	if err != nil || len(rows) != 2 {
		t.Fatalf("markers: %v %v", rows, err)
	}
	for _, row := range rows {
		if row.ContextID != change.TurnID || row.Role != models.SoloMessageRoleSystem {
			t.Fatalf("marker %+v", row)
		}
	}
}

func TestStaleResidentCallbacksCannotDetachReplacement(t *testing.T) {
	r := projectRecords(t)
	if err := r.BindOpeningResident("missing", 8, "configuration", "model", "", ""); err == nil {
		t.Fatal("missing session accepted")
	}
	if err := r.BindOpeningResident("a", 8, "configuration", "model", "", ""); err != nil {
		t.Fatal(err)
	}
	if r.MarkResidentReady("a", 7) || r.MarkResidentStartFailed("a", 7, "failed") || r.MarkResidentGone("a", 7, "gone") {
		t.Fatal("accepted stale callback")
	}
	if !r.MarkResidentRecovered("a") || r.MarkResidentRecovered("a") {
		t.Fatal("non-idempotent recovery")
	}
	if len(r.StartingOrRunningWithResident()) != 5 || len(r.SessionsWithResidentStatus(8, models.SoloStatusRunning)) != 1 {
		t.Fatal("incorrect running sessions")
	}
	if !r.MarkResidentGone("a", 8, "gone") {
		t.Fatal("failed to detach lost resident")
	}
	if b, err := r.ChatBinding(t.Context(), "b"); err != nil || !b.Running || b.SandboxID != 7 {
		t.Fatal("peer detached", err)
	}
}

func TestRecoveryOnlyObservesMatchingUnfinishedMessages(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "recover.db"))
	if err != nil {
		t.Fatal(err)
	}
	r := store.NewRecords(db)
	now := time.Now().UTC().Truncate(time.Microsecond)
	if err := db.Create(&models.SoloSession{ID: "a", UserID: "alice"}).Error; err != nil {
		t.Fatal(err)
	}
	rows := []models.SoloMessage{
		{ID: "turn", SessionID: "a", Role: models.SoloMessageRoleUser, CreatedAt: now},
		{ID: "attachment", SessionID: "a", TurnID: "turn", Role: models.SoloMessageRoleAssistant},
		{ID: "peer", SessionID: "b", TurnID: "turn", Role: models.SoloMessageRoleAssistant, Status: models.SoloMessageStatusOK},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if start, err := r.UnfinishedTurnStart("a", "turn"); err != nil || !start.Equal(now) {
		t.Fatalf("unfinished turn: %v %v", start, err)
	}
	if start, err := r.UnfinishedTurnStart("b", "turn"); err != nil || !start.IsZero() {
		t.Fatalf("foreign turn: %v %v", start, err)
	}
	if ok, err := r.SettleInterruptedTurn("a", "turn"); err != nil || !ok {
		t.Fatalf("settlement: %v %v", ok, err)
	}
	if start, err := r.UnfinishedTurnStart("a", "turn"); err != nil || !start.IsZero() {
		t.Fatalf("completed turn: %v %v", start, err)
	}
	if ok, err := r.SettleInterruptedTurn("a", "turn"); err != nil || !ok {
		t.Fatalf("repeat recovery reopened a settled turn: %v %v", ok, err)
	}
}

func TestPermanentDeletionRejectsLateInputAndPreparation(t *testing.T) {
	r := projectRecords(t)
	ctx := t.Context()
	row := models.SoloSession{ID: "closed", UserID: "alice", Status: models.SoloStatusClosed}
	if err := r.CreateSessionWithKey(ctx, "key", &row); err != nil {
		t.Fatal(err)
	}
	if err := r.SaveHandoffMessage(ctx, &row, "first", "review"); err != nil || !r.HasDialogue(row.ID) {
		t.Fatalf("missing initial handoff: %v", err)
	}

	// Reference pinning happens after loading the session but before the
	// input transaction. Let deletion commit in that exact interval.
	input := store.UserTurn{ID: "next", Text: "follow up", References: []models.MessageReference{{}}}
	_, err := r.SaveUserMessage(row.ID, input, time.Now(), func(session *models.SoloSession, refs []models.MessageReference) []models.MessageReference {
		if err := r.DeleteSessionRows(ctx, session, func(context.Context, *gorm.DB, string) error { return nil }); err != nil {
			t.Fatal(err)
		}
		return refs
	})
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("late input after deletion: %v", err)
	}
	if err := r.StopPreparingInput(row.ID, "first"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("late cancellation after deletion: %v", err)
	}
	r.RecordPreparationFailure(ctx, row.ID, "first", "", time.Now(), errors.New("setup failed"),
		func(_ lang.Tag, err error) string { return err.Error() })
	if r.HasDialogue(row.ID) {
		t.Fatal("late input or preparation failure recreated deleted history")
	}
}

func TestReplyCannotRecreateDeletedHistory(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "delete.db"))
	if err != nil {
		t.Fatal(err)
	}
	r := store.NewRecords(db)
	row := models.SoloSession{ID: "gone", UserID: "alice", Status: models.SoloStatusClosed}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	saved := r.SaveTurnResult(row.ID, "first", time.Now(), store.TurnResult{Text: "late output"},
		func(context.Context, string, string) ([]models.ArtifactAttachment, error) {
			// The other controller commits deletion while the worker collects files.
			return nil, db.Delete(&row).Error
		})
	var count int64
	if err := db.Model(&models.SoloMessage{}).Where("session_id = ?", row.ID).Count(&count).Error; err != nil || count != 0 || saved == nil {
		t.Fatalf("late reply survived deletion: count=%d save=%v query=%v", count, saved, err)
	}
}
