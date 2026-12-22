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
	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	"github.com/cocofhu/grasp/plugins/conversation/records/internal/store"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func projectRecords(t *testing.T) *store.Records {
	t.Helper()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "project.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range []struct{ id, user, project, space string }{{"a", "u", "project", "parent"}, {"b", "u", "project", "parent"}, {"c", "u", "project", "child"}, {"other", "v", "project", "foreign"}, {"unrelated", "u", "another", "outside"}} {
		row := conversationschema.Conversation{ID: entry.id, UserID: entry.user, Status: models.ConversationStatusRunning, ProjectID: entry.project, SpaceID: entry.space, WorkDir: "/workspace/" + entry.space, SandboxID: 7, Repos: []reporef.SessionRepo{{}}}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	return store.NewRecords(db)
}

func TestVisitOnlyDistinctOwnedCheckouts(t *testing.T) {
	r := projectRecords(t)
	seen := map[string]int{}
	if err := r.VisitWorkspaces(t.Context(), 7, "project", "u", func(space, dir string, repos []reporef.SessionRepo) error {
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
	fail := func(string, string, []reporef.SessionRepo) error { return failure }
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
	stale := errors.New("stale command")
	r := projectRecords(t).WithTurnGuard(func(_ *gorm.DB, _, turn, claim string) error {
		if claim != "owner-"+turn {
			return stale
		}
		return nil
	})
	ctx := t.Context()
	change := api.ContextChange{TurnID: "new-context", NewContext: true, Pending: models.ContextCommandNew, Text: "reset"}
	if err := r.WriteContextChange(ctx, "a", change, time.Now()); !errors.Is(err, stale) {
		t.Fatalf("unguarded command: %v", err)
	}
	change.Claim = "owner-new-context"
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
	compact := api.ContextChange{TurnID: "compact", Claim: "owner-compact", Pending: models.ContextCommandCompact}
	if err := r.WriteContextChange(ctx, "a", compact, time.Now()); err != nil {
		t.Fatal(err)
	}
	rows, err := r.Messages("a", "u")
	if err != nil || len(rows) != 2 {
		t.Fatalf("markers: %v %v", rows, err)
	}
	for _, row := range rows {
		if row.ContextID != change.TurnID || row.Role != models.ConversationMessageRoleSystem {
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
	row, err := r.Load("a")
	if err != nil {
		t.Fatal(err)
	}
	complete := func(observed *api.Session, status models.ConversationStatus) bool {
		t.Helper()
		changed, err := r.CompleteStartup(t.Context(), observed, status, "")
		if err != nil {
			t.Fatal(err)
		}
		return changed
	}
	for _, modify := range []func(*api.Session){func(stale *api.Session) { stale.SandboxID = 7 }, func(stale *api.Session) { stale.ChatID = "old" }, func(stale *api.Session) { stale.ChatVersion++ }} {
		stale := *row
		modify(&stale)
		if complete(&stale, models.ConversationStatusRunning) || complete(&stale, models.ConversationStatusError) || r.MarkResidentGone(&stale, "gone") {
			t.Fatal("accepted stale callback")
		}
	}
	if !complete(row, models.ConversationStatusRunning) || complete(row, models.ConversationStatusRunning) || complete(row, models.ConversationStatusError) {
		t.Fatal("non-idempotent recovery")
	}
	if len(r.StartingOrRunningWithResident()) != 5 || len(r.SessionsWithResidentStatus(8, models.ConversationStatusRunning)) != 1 {
		t.Fatal("incorrect running sessions")
	}
	if !r.MarkResidentGone(row, "gone") {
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
	r := store.NewRecords(db).WithTurnGuard(func(*gorm.DB, string, string, string) error { return nil })
	now := time.Now().UTC().Truncate(time.Microsecond)
	if err := db.Create(&conversationschema.Conversation{ID: "a", UserID: "alice"}).Error; err != nil {
		t.Fatal(err)
	}
	rows := []conversationschema.ConversationMessage{
		{ID: "turn", SessionID: "a", Role: models.ConversationMessageRoleUser, CreatedAt: now},
		{ID: "attachment", SessionID: "a", TurnID: "turn", Role: models.ConversationMessageRoleAssistant},
		{ID: "peer", SessionID: "b", TurnID: "turn", Role: models.ConversationMessageRoleAssistant, Status: models.ConversationMessageStatusOK},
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
	if ok, err := r.SettleOwnedTurn("a", "turn", "claim"); err != nil || !ok {
		t.Fatalf("settlement: %v %v", ok, err)
	}
	if start, err := r.UnfinishedTurnStart("a", "turn"); err != nil || !start.IsZero() {
		t.Fatalf("completed turn: %v %v", start, err)
	}
	if ok, err := r.SettleOwnedTurn("a", "turn", "claim"); err != nil || !ok {
		t.Fatalf("repeat recovery reopened a settled turn: %v %v", ok, err)
	}
}

func TestPermanentDeletionRejectsLateInputAndPreparation(t *testing.T) {
	r := projectRecords(t)
	ctx := t.Context()
	row := api.Session{ID: "closed", UserID: "alice", Status: models.ConversationStatusClosed}
	if err := r.CreateSessionWithKey(ctx, "key", &row); err != nil {
		t.Fatal(err)
	}
	if err := r.SaveHandoffMessage(ctx, &row, "first", "review"); err != nil || !r.HasDialogue(row.ID) {
		t.Fatalf("missing initial handoff: %v", err)
	}

	// Reference pinning happens after loading the session but before the
	// input transaction. Let deletion commit in that exact interval.
	input := conversationturn.UserTurn{ID: "next", Text: "follow up", References: []models.MessageReference{{}}}
	_, err := r.SaveUserMessage(row.ID, input, time.Now(), func(session *api.Session, refs []models.MessageReference) []models.MessageReference {
		if err := r.DeleteSessionRows(ctx, session, func(context.Context, *gorm.DB, string) error { return nil }); err != nil {
			t.Fatal(err)
		}
		return refs
	})
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("late input after deletion: %v", err)
	}
	if err := r.StopPreparingInput(row.ID, "first", "claim"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("late cancellation after deletion: %v", err)
	}
	if err := r.RecordPreparationFailure(ctx, row.ID, "first", "", time.Now(), errors.New("setup failed"),
		func(_ lang.Tag, err error) string { return err.Error() }, "claim"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("late preparation failure after deletion: %v", err)
	}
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
	row := conversationschema.Conversation{ID: "gone", UserID: "alice", Status: models.ConversationStatusClosed}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	saved := r.SaveTurnResult(row.ID, "first", time.Now(), conversationturn.TurnResult{Text: "late output"},
		func(context.Context, string, string) ([]models.ArtifactAttachment, error) {
			// The other controller commits deletion while the worker collects files.
			return nil, db.Delete(&row).Error
		})
	var count int64
	if err := db.Model(&conversationschema.ConversationMessage{}).Where("session_id = ?", row.ID).Count(&count).Error; err != nil || count != 0 || saved == nil {
		t.Fatalf("late reply survived deletion: count=%d save=%v query=%v", count, saved, err)
	}
}

func TestRecoverySettlesOnlyMatchingTurnIDs(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "recover.db"))
	if err != nil {
		t.Fatal(err)
	}
	r := store.NewRecords(db).WithTurnGuard(func(*gorm.DB, string, string, string) error { return nil })
	if err := db.Create(&conversationschema.Conversation{ID: "s", UserID: "alice"}).Error; err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	rows := []conversationschema.ConversationMessage{
		{ID: "pending", SessionID: "s", Role: models.ConversationMessageRoleUser, CreatedAt: at},
		{ID: "unrelated", SessionID: "s", Role: models.ConversationMessageRoleAssistant, Status: models.ConversationMessageStatusOK, CreatedAt: at},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if settled, err := r.SettleOwnedTurn("s", "pending", "claim"); err != nil || !settled {
		t.Fatalf("settlement: %v %v", settled, err)
	}
	states, err := r.SavedTurnStates(t.Context(), "s", []string{"pending"})
	if err != nil || states["pending"] != api.TurnStopped {
		t.Fatalf("unrelated reply blocked settlement: %v %v", states, err)
	}
}

func TestCancelledPreparationCommitsOutsideWorkerTransaction(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "cancelled.db"))
	if err != nil {
		t.Fatal(err)
	}
	r := store.NewRecords(db).WithTurnGuard(func(*gorm.DB, string, string, string) error { return nil })
	row := api.Session{ID: "session", UserID: "alice", AgentLanguage: string(lang.EN)}
	if err := r.CreateSessionWithKey(t.Context(), "key", &row); err != nil {
		t.Fatal(err)
	}
	if err := r.SaveHandoffMessage(t.Context(), &row, "turn", "user"); err != nil {
		t.Fatal(err)
	}
	// The worker transaction is already closed when cancellation cleanup runs.
	tx := db.Begin()
	if err := tx.Rollback().Error; err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(database.WithTx(t.Context(), tx))
	cancel()
	if err := r.RecordPreparationFailure(ctx, row.ID, "turn", "", time.Now(), context.Canceled,
		func(l lang.Tag, _ error) string { return string(l) }, "claim"); err != nil {
		t.Fatalf("record cancelled preparation: %v", err)
	}
	messages, err := r.Messages(row.ID, row.UserID)
	if err != nil || len(messages) != 2 {
		t.Fatalf("missing terminal reply: got %d messages, err=%v", len(messages), err)
	}
	for _, message := range messages {
		if message.Status != models.ConversationMessageStatusStopped || message.Error != string(lang.EN) {
			t.Errorf("unexpected terminal state status=%q language=%q", message.Status, message.Error)
		}
	}
}

func TestReferenceInstructionsRequireAnchorFromTargetSession(t *testing.T) {
	r := projectRecords(t)
	for _, id := range []string{"a", "other"} {
		if err := r.SaveHandoffMessage(t.Context(), &api.Session{ID: id}, "turn-"+id, id); err != nil {
			t.Fatal(err)
		}
	}
	if rows, ok := r.ReadReferenceInstructions("a", "turn-other"); ok || len(rows) != 0 {
		t.Fatal("accepted an anchor from an unrelated conversation")
	}
	if rows, ok := r.ReadReferenceInstructions("a", "turn-a"); !ok || len(rows) != 1 || rows[0].Content != "a" {
		t.Fatal("did not return the target's pinned instructions")
	}
}

func TestRetryCommittedInputPreservesOriginalReferences(t *testing.T) {
	r := projectRecords(t).WithTurnGuard(func(*gorm.DB, string, string, string) error { return nil })
	input := conversationturn.UserTurn{ID: "ack", Text: "check the attached revision", References: []models.MessageReference{{ID: "item"}}}
	save := func(anchor string) (conversationturn.SavedUser, error) {
		return r.SaveUserMessage("a", input, time.Now(), func(_ *api.Session, _ []models.MessageReference) []models.MessageReference {
			return []models.MessageReference{{ID: "item", Anchor: anchor}}
		})
	}
	if _, err := save("first"); err != nil {
		t.Fatal(err)
	}
	// The transaction committed, but the controller lost its acknowledgement.
	got, err := save("newer")
	if err != nil || len(got.References) != 1 || got.References[0].Anchor != "first" {
		t.Fatalf("wrong references on retry: %+v %v", got, err)
	}
	rows, err := r.Messages("a", "u")
	if err != nil || len(rows) != 1 || rows[0].ID != input.ID {
		t.Fatalf("unexpected repeated input: %v %v", rows, err)
	}
	input.Text = "different request"
	if _, err := save("other"); !errors.Is(err, gorm.ErrInvalidData) {
		t.Fatalf("accepted conflicting input: %v", err)
	}
}

func TestSessionLanguageUsesTheStoredAgentLanguage(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "language.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	records := store.NewRecords(db)
	if got := records.SessionLanguage("missing"); got != lang.Default {
		t.Fatalf("missing session language = %q", got)
	}
	for _, language := range []lang.Tag{lang.EN, lang.ZH} {
		row := conversationschema.Conversation{ID: string(language), SandboxID: 1, AgentLanguage: string(language)}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		if got := records.SessionLanguage(row.ID); got != language {
			t.Fatalf("language=%q", got)
		}
	}
}
