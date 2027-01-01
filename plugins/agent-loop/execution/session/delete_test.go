package session

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
)

func requireConversationConflict(t *testing.T, err error, code apperr.Code) {
	t.Helper()
	if problem, ok := errors.AsType[*apperr.Error](err); !ok || problem.Code != code || problem.Status != http.StatusConflict {
		t.Fatalf("expected 409 %s, got %v", code, err)
	}
}

func TestClosingConflictsRemainDistinctFromClosedSessions(t *testing.T) {
	s, row := readySource(t)
	ctx := t.Context()
	s.releasing.Store(row.ID, struct{}{})
	_, err := s.Close(ctx, row.ID, row.UserID)
	requireConversationConflict(t, err, conversationcodes.SessionClosing)
	_, err = s.Restart(ctx, row.ID, row.UserID)
	requireConversationConflict(t, err, conversationcodes.SessionClosing)
	requireConversationConflict(t, s.Delete(ctx, row.ID, row.UserID), conversationcodes.SessionClosing)
	requireConversationConflict(t, s.CheckWorkspaceSessions(ctx, row.UserID, row.ProjectID, projectapi.RemovalScope{SpaceIDs: []string{row.SpaceID}}), conversationcodes.SessionClosing)
	s.releasing.Delete(row.ID)
	if _, err := s.Close(ctx, row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
}

func newDeletionSide(t *testing.T, s *Service, parent *conversationapi.Session) string {
	t.Helper()
	child, err := s.Create(t.Context(), parent.UserID, conversationopsapi.CreateInput{
		ProjectID: parent.ProjectID, SpaceID: parent.SpaceID, ParentSessionID: parent.ID,
		AgentName: parent.AgentName, RequestID: uuid.NewString(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return child.ID
}

func TestDeleteMainCancelsSideChats(t *testing.T) {
	s, main := readySourceOn(t, turnFixture(t, 1, t.TempDir()))
	ctx := t.Context()
	user := main.UserID
	a, b := newDeletionSide(t, s, main), newDeletionSide(t, s, main)
	chat := newGateChat(true)
	defer chat.release()
	s.SetChatterForTest(chat)
	if _, err := s.SendWithReferences(a, user, "running", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "side turn started", chat.started)
	if _, err := s.SendWithReferences(a, user, "waiting", nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Close(ctx, b, user); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, main.ID, user); !apperr.IsCode(err, conversationcodes.SessionCloseRequired) {
		t.Fatal("expected an explicit close before deletion", err)
	}
	if _, err := s.Close(ctx, main.ID, user); err != nil {
		t.Fatal(err)
	}
	row, err := s.Load(a)
	if err != nil || row.Status != sessionstate.Running {
		t.Fatal("closing the main chat stopped a side chat", err)
	}
	if err := s.Delete(ctx, main.ID, "another-user"); err == nil {
		t.Fatal("another account deleted the group")
	}
	deleted, err := s.DeleteChats(ctx, main.ID, user)
	if err != nil || len(deleted) != 3 {
		t.Fatal(deleted, err)
	}
	for _, id := range []string{main.ID, a, b} {
		if _, err := s.Load(id); !apperr.IsCode(err, conversationcodes.SessionNotFound) || !slices.Contains(deleted, id) || s.lookup(id) != nil {
			t.Fatal("chat survived deletion", id, err)
		}
	}
	if err := s.checkSessionsIdle(ctx, deleted); err != nil {
		t.Fatal(err)
	}
	var n int64
	if err := s.db.Model(&conversationschema.ConversationMessage{}).Where("session_id IN ?", deleted).Count(&n).Error; err != nil || n != 0 {
		t.Fatal("orphaned messages", n, err)
	}
	chat.mu.Lock()
	defer chat.mu.Unlock()
	if len(chat.prompts) != 1 {
		t.Fatal("queued message dispatched during deletion")
	}
}

type failedSideRelease struct{ sandboxops.ProjectRuntime }

func (failedSideRelease) CloseChat(context.Context, conversationapi.ChatBinding) error {
	return errors.New("release offline")
}

func TestDeleteSideAndRetryMain(t *testing.T) {
	s, main := readySource(t)
	ctx := t.Context()
	a, b := newDeletionSide(t, s, main), newDeletionSide(t, s, main)
	if _, err := s.Close(ctx, a, main.UserID); err != nil {
		t.Fatal(err)
	}
	ids, err := s.DeleteChats(ctx, a, main.UserID)
	if err != nil || !slices.Equal(ids, []string{a}) {
		t.Fatal("deleting one side affected other sessions", ids, err)
	}
	if _, err := s.Close(ctx, main.ID, main.UserID); err != nil {
		t.Fatal(err)
	}
	env := s.env
	s.env = failedSideRelease{env}
	if err := s.Delete(ctx, main.ID, main.UserID); err == nil {
		t.Fatal("ignored side release failure")
	}
	s.env = env
	assertReleasePending(t, s, b)
	group, err := s.ChatGroup(ctx, b)
	if err != nil || len(group) != 2 || group[0].ID != main.ID {
		t.Fatal("lost parent on failed release", err)
	}
	ids, err = s.DeleteChats(ctx, main.ID, main.UserID)
	if err != nil || !slices.Equal(ids, []string{main.ID, b}) {
		t.Fatal("retry did not finish deletion", ids, err)
	}
}

func TestDeleteRetainedChatGroupBeyondSidebar(t *testing.T) {
	s := New(newTestDB(t), nil, nil, nil)
	ctx := t.Context()
	main := conversationapi.Session{ID: "main", ProjectID: "project", SpaceID: "one", UserID: "alice", Status: sessionstate.Closed, WorkspaceDeleted: true}
	for i := 0; i <= 201; i++ {
		row := main
		if i != 0 {
			row.ID, row.SourceSessionID = fmt.Sprintf("child-%03d", i), main.ID
		}
		if err := s.CreateSession(&row); err != nil {
			t.Fatal(err)
		}
	}
	others := []conversationapi.Session{main, main, main}
	others[0].ID, others[0].SpaceID = "other-checkout", "two"
	others[1].ID, others[1].UserID = "other-user", "bob"
	others[2].ID, others[2].ProjectID = "other-project", "project2"
	for i := range others {
		if err := s.CreateSession(&others[i]); err != nil {
			t.Fatal(err)
		}
	}
	collections := 0
	s.SetPreviewRetirement(func(context.Context) error {
		collections++
		return nil
	})
	failure := errors.New("retire failed")
	var calls int
	s.SetWorkspaceRetirement(func(tx *gorm.DB, ids []string) error {
		calls++
		if !slices.Equal(ids, []string{"one"}) {
			t.Fatal(ids)
		}
		if calls == 1 {
			return failure
		}
		return nil
	})
	if err := s.Delete(ctx, main.ID, main.UserID); !errors.Is(err, failure) {
		t.Fatal("expected injected retirement failure", err)
	}
	if collections != 1 {
		t.Fatal("retired previews for a rolled-back deletion", collections)
	}
	saved, err := s.Require(main.ID, main.UserID)
	if err != nil {
		t.Fatal(err)
	}
	left, err := s.DeletionGroup(ctx, saved)
	if err != nil || len(left) != 202 {
		t.Fatal("partial delete", len(left), err)
	}
	deleted, err := s.DeleteChats(ctx, main.ID, main.UserID)
	if err != nil || len(deleted) != 202 || calls != 2 {
		t.Fatal(len(deleted), calls, err)
	}
	if collections != 2 {
		t.Fatal("missing preview retirement after successful deletion", collections)
	}
	for _, other := range others {
		if _, err := s.Require(other.ID, other.UserID); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDeleteChatGroupRejectsStaleSnapshot(t *testing.T) {
	s, main := readySource(t)
	ctx := t.Context()
	child := newDeletionSide(t, s, main)
	for _, id := range []string{child, main.ID} {
		if _, err := s.Close(ctx, id, main.UserID); err != nil {
			t.Fatal(err)
		}
	}
	row, err := s.Load(main.ID)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := s.DeletionGroup(ctx, row)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Restart(ctx, child, main.UserID); err != nil {
		t.Fatal(err)
	}
	if err := s.deleteChatGroup(ctx, snapshot); !apperr.IsCode(err, apperr.RequestConflict) {
		t.Fatal("deleted stale group", err)
	}
	group, err := s.ChatGroup(ctx, child)
	if err != nil || len(group) != 2 || group[0].ID != main.ID || group[1].Status != sessionstate.Running {
		t.Fatal("restarted chat or its parent was removed", err)
	}
}

// A user may confirm deletion while a reply is streaming. The UI closes the
// chat and immediately submits DELETE without a second confirmation.
func TestDeleteJustClosedChat(t *testing.T) {
	s, main := readySourceOn(t, turnFixture(t, 1, t.TempDir()))
	ctx := t.Context()
	child := newDeletionSide(t, s, main)
	chat := drainingChat{entered: make(chan struct{}), release: make(chan struct{})}
	finish := sync.OnceFunc(func() { close(chat.release) })
	defer finish()
	s.SetChatterForTest(chat)
	if _, err := s.SendWithReferences(main.ID, main.UserID, "in progress", nil, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-chat.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("reply did not start")
	}
	if _, err := s.Close(ctx, main.ID, main.UserID); err != nil {
		t.Fatal(err)
	}
	requireConversationConflict(t, s.checkSessionsIdle(ctx, []string{main.ID}), conversationcodes.SessionReplyPending)
	_, restartErr := s.Restart(ctx, main.ID, main.UserID)
	requireConversationConflict(t, restartErr, conversationcodes.SessionReplyPending)
	// Simulate an asynchronous cancellation acknowledgement after Close.
	timer := time.AfterFunc(60*time.Millisecond, finish)
	defer timer.Stop()
	deleted, err := s.DeleteChats(ctx, main.ID, main.UserID)
	if err != nil || !slices.Equal(deleted, []string{main.ID, child}) {
		t.Fatal("expected one successful delete", deleted, err)
	}
}
