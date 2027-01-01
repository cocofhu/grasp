package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/google/uuid"
	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/avatar"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationrecords "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	projectscodes "github.com/cocofhu/grasp/plugins/projects/api/errcodes"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func TestWorkspaceRemovalPreviewExceedsSidebarLimit(t *testing.T) {
	s := New(newTestDB(t), nil, nil, nil)
	ids := []string{"target", "child"}
	statuses := []sessionstate.Status{sessionstate.Running, sessionstate.Starting, sessionstate.Closing,
		sessionstate.Closed, sessionstate.Error}
	want := make([]projectapi.RemovalSession, 201)
	for i := range want {
		row := conversationapi.Session{ID: fmt.Sprintf("chat-%03d", i), UserID: "alice", ProjectID: "work", SpaceID: ids[i%len(ids)],
			Title: fmt.Sprintf("Chat %d", i), Status: statuses[i%len(statuses)]}
		if err := s.CreateSession(&row); err != nil {
			t.Fatal(err)
		}
		want[i] = projectapi.RemovalSession{ID: row.ID, SpaceID: row.SpaceID, Title: row.Title}
	}
	for _, row := range []conversationapi.Session{
		{ID: "sibling", UserID: "alice", ProjectID: "work", SpaceID: "other"},
		{ID: "private", UserID: "bob", ProjectID: "work", SpaceID: "child"},
		{ID: "outside", UserID: "alice", ProjectID: "elsewhere", SpaceID: "target"},
	} {
		if err := s.CreateSession(&row); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.PreviewWorkspaceSessions(t.Context(), "alice", "work", projectapi.RemovalScope{SpaceIDs: ids})
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("preview did not match all 201 selected chats: %d rows, %v", len(got), err)
	}
	empty, err := s.PreviewWorkspaceSessions(t.Context(), "alice", "work", projectapi.RemovalScope{SpaceIDs: []string{"empty"}})
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("wrong empty preview: %+v %v", empty, err)
	}
}

func TestCloseWorkspaceSessionsRequiresExactScope(t *testing.T) {
	ctx := t.Context()
	s := New(newTestDB(t), nil, nil, nil)
	spaces := []string{"target", "copy"}
	ids := []string{"running", "starting", "closed", "failed"}
	rows := []conversationapi.Session{
		{ID: "running", UserID: "alice", ProjectID: "work", SpaceID: "target", Status: sessionstate.Running, ChatID: "worker", Restarts: 2},
		{ID: "starting", UserID: "alice", ProjectID: "work", SpaceID: "copy", Status: sessionstate.Starting},
		{ID: "closed", UserID: "alice", ProjectID: "work", SpaceID: "copy", Status: sessionstate.Closed},
		{ID: "failed", UserID: "alice", ProjectID: "work", SpaceID: "target", Status: sessionstate.Error},
		{ID: "sibling", UserID: "alice", ProjectID: "work", SpaceID: "other", SourceSessionID: "running", Status: sessionstate.Running},
		{ID: "private", UserID: "bob", ProjectID: "work", SpaceID: "target", Status: sessionstate.Running},
		{ID: "outside", UserID: "alice", ProjectID: "elsewhere", SpaceID: "copy", Status: sessionstate.Running},
	}
	for i := range rows {
		if err := s.CreateSession(&rows[i]); err != nil {
			t.Fatal(err)
		}
	}
	closeSelected := func(ctx context.Context, expected []string) error {
		return s.CloseWorkspaceSessions(ctx, "alice", "work", projectapi.RemovalScope{SpaceIDs: spaces}, expected)
	}
	for _, stale := range [][]string{nil, {}, ids[:3], {"running", "starting", "closed", "private"}, {"running", "starting", "closed", "closed"}} {
		requireConversationConflict(t, closeSelected(ctx, stale), apperr.RequestConflict)
	}
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		requireConversationConflict(t, closeSelected(database.WithTx(ctx, tx), ids), apperr.RequestConflict)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		for _, want := range rows {
			got, err := s.Load(want.ID)
			if err != nil || got.Status != want.Status || got.ChatVersion != want.ChatVersion || got.WorkspaceDeleted {
				t.Fatalf("unexpected state for %s: %+v %v", want.ID, got, err)
			}
		}
	}
	check()
	for range 2 {
		if err := closeSelected(ctx, ids); err != nil {
			t.Fatal(err)
		}
	}
	for i := range rows[:2] {
		rows[i].Status = sessionstate.Closed
		rows[i].ChatVersion += 2
	}
	check()
	if err := s.CloseWorkspaceSessions(ctx, "alice", "work", projectapi.RemovalScope{SpaceIDs: []string{"empty"}}, []string{}); err != nil {
		t.Fatal(err)
	}
}

func TestCloseWorkspaceSessionsDrainsTurnsAndPreservesHistory(t *testing.T) {
	ctx := t.Context()
	s, main := readySourceOn(t, turnFixture(t, 1, t.TempDir()))
	child := newDeletionSide(t, s, main)
	chat := newGateChat(true)
	defer chat.release()
	s.SetChatterForTest(chat)
	if _, err := s.SendWithReferences(main.ID, main.UserID, "running", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first turn dispatched", chat.started)
	if _, err := s.SendWithReferences(main.ID, main.UserID, "queued", nil, nil); err != nil {
		t.Fatal(err)
	}
	spaces := []string{main.SpaceID}
	if err := s.CloseWorkspaceSessions(ctx, main.UserID, main.ProjectID, projectapi.RemovalScope{SpaceIDs: spaces}, []string{child, main.ID}); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckWorkspaceSessions(ctx, main.UserID, main.ProjectID, projectapi.RemovalScope{SpaceIDs: spaces}); err != nil {
		t.Fatal(err)
	}
	if n, _ := pendingTurnCount(t, s, main.ID); n != 0 || chat.count() != 1 {
		t.Fatalf("pending=%d dispatched=%d", n, chat.count())
	}
	for _, id := range []string{main.ID, child} {
		row, err := s.Load(id)
		if err != nil || row.Status != sessionstate.Closed || row.WorkspaceDeleted {
			t.Fatalf("worker not released cleanly: %+v %v", row, err)
		}
	}
	if history, err := s.Messages(main.ID, main.UserID); err != nil || len(history) == 0 || history[0].Content != "running" {
		t.Fatalf("missing history: %+v %v", history, err)
	}
}

func TestCloseWorkspaceSessionsRetriesWorkerRelease(t *testing.T) {
	s, row := readySource(t)
	closeSelected := func() error {
		return s.CloseWorkspaceSessions(t.Context(), row.UserID, row.ProjectID, projectapi.RemovalScope{SpaceIDs: []string{row.SpaceID}}, []string{row.ID})
	}
	env := s.env
	s.env = failedSideRelease{env}
	if err := closeSelected(); err == nil {
		t.Fatal("ignored release failure")
	}
	assertReleasePending(t, s, row.ID)
	s.env = env
	if err := closeSelected(); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceAdmissionRollsBackSessionReopen(t *testing.T) {
	ctx := t.Context()
	db := newTestDB(t)
	s := New(db, nil, nil, nil)
	s.SetProjects(projects.New(db, nil, nil, nil), nil)
	loc, err := s.projects.Resolve(ctx, "alice", testProject(t, s, nil), "")
	if err != nil {
		t.Fatal(err)
	}
	row := conversationapi.Session{ID: "closed", UserID: "alice", ProjectID: loc.ProjectID, SpaceID: loc.SpaceID, Status: sessionstate.Closed}
	if err := s.CreateSession(&row); err != nil {
		t.Fatal(err)
	}
	abort := errors.New("abort before publishing")
	err = s.publishSession(ctx, row.UserID, loc, func(txCtx context.Context) error {
		next := row
		next.Status = sessionstate.Running
		changed, err := s.TransitionChat(txCtx, &row, &next)
		if err != nil || !changed {
			t.Fatalf("reopen rejected: %v", err)
		}
		return abort
	})
	if !errors.Is(err, abort) {
		t.Fatal(err)
	}
	got, err := s.Load(row.ID)
	if err != nil || got.Status != row.Status || got.ChatID != row.ChatID || got.ChatVersion != row.ChatVersion {
		t.Fatalf("reopen outlived workspace admission: %+v %v", got, err)
	}
	err = s.publishSession(ctx, "bob", loc, func(context.Context) error {
		t.Fatal("published in someone else's workspace")
		return nil
	})
	if err == nil {
		t.Fatal("expected workspace access error")
	}
}

func TestWorkspaceRetirementPreservesSearchableReadOnlyHistory(t *testing.T) {
	ctx := t.Context()
	db := newTestDB(t)
	s := New(db, nil, nil, nil)
	const user, project, space, id = "alice", "work", "target", "retained"
	row := conversationapi.Session{ID: id, ProjectID: project, SpaceID: space, UserID: user, Status: sessionstate.Closed,
		Title: "Find this transcript", SandboxID: 42, WorkDir: "somewhere", ChatID: "binding"}
	if err := s.CreateSessionWithKey(ctx, "reserved", &row); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&conversationschema.ConversationMessage{ID: "m", SessionID: id, Role: messageapi.ConversationMessageRoleUser, Content: "saved text"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&turnqueueschema.ChatReceipt{SessionID: id, RequestID: "request", TurnID: "m", Digest: "digest"}).Error; err != nil {
		t.Fatal(err)
	}
	for _, other := range []conversationapi.Session{
		{ID: "other-project", UserID: user, ProjectID: "other", SpaceID: space, Status: sessionstate.Running},
		{ID: "child", UserID: user, ProjectID: project, SpaceID: "child", Status: sessionstate.Running},
		{ID: "another-owner", UserID: "bob", ProjectID: project, SpaceID: space, Status: sessionstate.Running},
	} {
		if err := s.CreateSession(&other); err != nil {
			t.Fatal(err)
		}
	}
	s.runtime.Acquire(id)
	spaces := []string{space}
	if err := s.CheckWorkspaceSessions(ctx, user, project, projectapi.RemovalScope{SpaceIDs: spaces}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.RetireWorkspaceSessions(ctx, user, project, projectapi.RemovalScope{SpaceIDs: spaces}, false); err != nil {
			t.Fatal(err)
		}
	}
	saved, err := s.Require(id, user)
	if err != nil || !saved.WorkspaceDeleted || saved.SpaceID != space || saved.ProjectID != project || saved.Status != sessionstate.Closed ||
		saved.SandboxID != 0 || saved.ChatID != "" || saved.WorkDir != "" || saved.ClosedAt == nil || saved.ChatVersion != 1 {
		t.Fatalf("unsafe history: %+v %v", saved, err)
	}
	assertRetiredHistoryReadable(t, s, conversationrecords.ReferenceIndex(db), id, user)
	for _, other := range []string{"other-project", "child", "another-owner"} {
		got, err := s.Load(other)
		if err != nil || got.WorkspaceDeleted || got.Status != sessionstate.Running {
			t.Fatalf("unrelated session changed: %+v %v", got, err)
		}
	}
	assertRetiredHistoryReadOnly(t, s, id, user)
	if err := s.Delete(ctx, id, user); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreationSessionID(ctx, "reserved", ""); err == nil {
		t.Fatal("deleted session key could be reused")
	}
	for _, model := range []any{&conversationschema.ConversationMessage{}, &turnqueueschema.ChatReceipt{}} {
		var count int64
		if err := db.Model(model).Where("session_id = ?", id).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("left %d rows: %v", count, err)
		}
	}
}

func assertRetiredHistoryReadable(t *testing.T, s *Service, index conversationapi.ReferenceIndex, id, user string) {
	t.Helper()
	view, err := s.Get(t.Context(), id, user)
	if err != nil || view.Sandbox != nil || !view.WorkspaceDeleted {
		t.Fatalf("history view %+v %v", view, err)
	}
	record, err := s.SessionRecord(id, user)
	if err != nil || !record.WorkspaceDeleted {
		t.Fatalf("missing marker %+v %v", record, err)
	}
	page, err := s.MessagePage(id, user, "", 20)
	if err != nil || len(page.Messages) != 1 || page.Messages[0].Content != "saved text" {
		t.Fatalf("lost transcript: %+v %v", page, err)
	}
	if _, err := s.MessagePage(id, "bob", "", 20); err == nil {
		t.Fatal("history leaked to another user")
	}
	result, err := index.ReferenceCandidates(t.Context(), user, "", "Find this", 1)
	if err != nil || len(result) != 1 || result[0].ID != id {
		t.Fatalf("search lost history: %+v %v", result, err)
	}
}

func assertRetiredHistoryReadOnly(t *testing.T, s *Service, id, user string) {
	t.Helper()
	ctx := t.Context()
	readOnly := func(err error) {
		t.Helper()
		var app *apperr.Error
		if !errors.As(err, &app) || app.Code != projectscodes.WorkspaceUnavailable {
			t.Fatalf("expected read-only rejection, got %v", err)
		}
	}
	_, err := s.Restart(ctx, id, user)
	readOnly(err)
	_, err = s.Close(ctx, id, user)
	readOnly(err)
	_, err = s.SetCurrentModelRouteSettings(ctx, id, user, nil, nil, nil, nil)
	readOnly(err)
	_, err = s.PatchSession(ctx, id, user, conversationapi.SessionPatch{Title: new("different")})
	readOnly(err)
	_, err = s.PatchSession(ctx, id, user, conversationapi.SessionPatch{Avatar: new(avatar.Random())})
	readOnly(err)
	_, err = s.QueueTurn(id, user, conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: "hello"})
	readOnly(err)
	readOnly(cancelFixtureTurn(t, s, id, user, "readonly"))
}

func TestWorkspaceRetirementRequiresClosedSessionsBeforeDeletingChats(t *testing.T) {
	ctx := t.Context()
	db := newTestDB(t)
	s := New(db, nil, nil, nil)
	ids := []string{"first", "second"}
	for _, id := range ids {
		session := conversationapi.Session{ID: id, UserID: "user", ProjectID: "project", SpaceID: id, Status: sessionstate.Error}
		if err := s.CreateSessionWithKey(ctx, "key-"+id, &session); err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&conversationschema.ConversationMessage{ID: "m-" + id, SessionID: id, Content: "hello"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	set := func(status sessionstate.Status) {
		t.Helper()
		if err := db.Model(&conversationschema.Conversation{}).Where("id = ?", "second").Update("status", status).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, status := range []sessionstate.Status{sessionstate.Starting, sessionstate.Running, sessionstate.Closing} {
		set(status)
		if err := s.CheckWorkspaceSessions(ctx, "user", "project", projectapi.RemovalScope{SpaceIDs: ids}); err == nil {
			t.Fatalf("accepted %s", status)
		}
		if err := s.RetireWorkspaceSessions(ctx, "user", "project", projectapi.RemovalScope{SpaceIDs: ids}, true); err == nil {
			t.Fatalf("deleted %s", status)
		}
	}
	set(sessionstate.Closed)
	rows, err := s.WorkspaceSessions(ctx, "user", "project", ids)
	if err != nil || len(rows) != 2 {
		t.Fatalf("partial deletion before final check: %v %v", rows, err)
	}
	set(sessionstate.Running)
	if err := s.RetireWorkspaceRows(ctx, rows, true, deleteSessionChanges, func(*gorm.DB) error { return nil }); err == nil {
		t.Fatal("stale snapshot deleted reopened session")
	}
	if messages, err := s.Messages("first", "user"); err != nil || len(messages) != 1 {
		t.Fatalf("partial deletion after rollback: %+v %v", messages, err)
	}
	set(sessionstate.Closed)
	if err := s.RetireWorkspaceSessions(ctx, "user", "project", projectapi.RemovalScope{SpaceIDs: ids}, true); err != nil {
		t.Fatal(err)
	}
	if err := s.RetireWorkspaceSessions(ctx, "user", "project", projectapi.RemovalScope{SpaceIDs: ids}, true); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if _, err := s.Load(id); err == nil {
			t.Fatal("session retained", id)
		}
		if _, err := s.CreationSessionID(ctx, "key-"+id, ""); err == nil {
			t.Fatal("released creation key", id)
		}
	}
}

func TestArchivedHistoryDoesNotEvictOtherProjects(t *testing.T) {
	s := New(newTestDB(t), nil, nil, nil)
	live := conversationapi.Session{ID: "active", UserID: "alice", ProjectID: "other", SpaceID: "other", Status: sessionstate.Running}
	if err := s.CreateSession(&live); err != nil {
		t.Fatal(err)
	}
	var first conversationapi.Session
	for i := range 201 {
		row := conversationapi.Session{ID: fmt.Sprintf("old-%03d", i), UserID: "alice", ProjectID: "work", SpaceID: "child", Status: sessionstate.Closed}
		if err := s.CreateSession(&row); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = row
		}
	}
	if err := s.RetireWorkspaceSessions(t.Context(), "alice", "work", projectapi.RemovalScope{SpaceIDs: []string{"child"}}, false); err != nil {
		t.Fatal(err)
	}
	rows, err := s.ListOwned("alice", false)
	if err != nil || len(rows) != 201 || !slices.ContainsFunc(rows, func(row conversationapi.Session) bool { return row.ID == live.ID }) {
		t.Fatalf("rows=%d err=%v", len(rows), err)
	}
	archived, err := s.Load(first.ID)
	if err != nil || !archived.WorkspaceDeleted || !archived.UpdatedAt.Equal(first.UpdatedAt) {
		t.Fatalf("archive changed last activity: %v %v", archived, err)
	}
}

func TestRemovalWithoutWorkspacePlugin(t *testing.T) {
	db := newTestDB(t)
	if db.Migrator().HasTable("workspace_change_baselines") {
		if err := db.Migrator().DropTable("workspace_change_baselines"); err != nil {
			t.Fatal(err)
		}
	}
	s := New(db, nil, nil, nil)
	row := conversationapi.Session{ID: "closed", UserID: "alice", ProjectID: "work", SpaceID: "one", Status: sessionstate.Closed}
	if err := s.CreateSession(&row); err != nil {
		t.Fatal(err)
	}
	refused := errors.New("retirement refused")
	s.SetWorkspaceRetirement(func(tx *gorm.DB, ids []string) error {
		if tx == db || !slices.Equal(ids, []string{"one"}) {
			t.Fatal("wrong retirement scope")
		}
		return refused
	})
	retire := func() error {
		return s.RetireWorkspaceSessions(t.Context(), "alice", "work", projectapi.RemovalScope{SpaceIDs: []string{"one"}}, true)
	}
	if err := retire(); !errors.Is(err, refused) {
		t.Fatalf("retirement did not fail: %v", err)
	}
	s.SetWorkspaceRetirement(nil)
	if _, err := s.SessionRecord(row.ID, row.UserID); err != nil {
		t.Fatalf("retirement did not roll back: %v", err)
	}
	if err := retire(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionRecord(row.ID, row.UserID); err == nil {
		t.Fatal("session retained")
	}
}
