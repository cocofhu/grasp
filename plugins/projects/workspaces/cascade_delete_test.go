package projects_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session/sessiontest"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/projectstate"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/internal/store"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func TestCascadeWorkspaceProtectsRunningChatsUntilPreflight(t *testing.T) {
	f := newFixture(t)
	task := f.create(api.SpaceInput{Name: "Task"})
	copySpace := f.create(api.SpaceInput{Name: "Review", SourceSpaceID: task.ID, Isolated: true})
	chats := &sessionRemoval{busy: copySpace.ID, chats: []api.RemovalSession{
		{ID: "a", SpaceID: task.ID}, {ID: "b", SpaceID: copySpace.ID}, {ID: "outside", SpaceID: f.root.DefaultSpaceID},
	}}
	f.service.SetWorkspaceSessions(chats)
	path := f.spaces() + "/" + task.ID + "/delete"
	in := api.DeleteInput{DeleteTask: true, ExpectedSpaceIDs: []string{task.ID, copySpace.ID}}
	send := func(code int) { t.Helper(); request(t, f.router, "alice", "POST", path, in, code, nil) }
	send(409)
	in.CloseSessions = true
	send(409)
	in.ExpectedSessionIDs = []string{"a", "outside"}
	send(409)
	in.DeleteSessions, in.CloseSessions = true, false
	in.ExpectedSessionIDs = []string{"b", "a"}
	dirty := f.path(copySpace.ID, "changes")
	write(t, dirty, "unsaved")
	send(409)
	if chats.closed != nil || chats.retired != nil || read(t, dirty) != "unsaved" {
		t.Fatal("worker or worktree affected before preflight")
	}
	if err := os.Remove(dirty); err != nil {
		t.Fatal(err)
	}
	chats.closeErr = errors.New("worker unavailable")
	send(500)
	if loc, err := f.service.Resolve(t.Context(), "alice", f.root.ID, task.ID); err != nil || !loc.Ready || chats.retired != nil {
		t.Fatal("failed close reserved the task", loc, err)
	}
	chats.closeErr, chats.fail = nil, true
	send(500)
	if !slices.Equal(chats.closed, []string{"a", "b"}) || chats.busy != "" {
		t.Fatal("unexpected worker scope", chats.closed)
	}
	chats.fail, chats.closeErr = false, errors.New("must not close again")
	in.DeleteSessions, in.CloseSessions = false, true
	send(409)
	in.DeleteSessions = true
	send(200)
	if !chats.remove || !slices.Equal(chats.retired, in.ExpectedSpaceIDs) {
		t.Fatal("incorrect retirement", chats)
	}
}

func TestCascadeProjectRechecksActivityAroundClose(t *testing.T) {
	ctx := t.Context()
	f := newFixture(t)
	chats := &sessionRemoval{chats: []api.RemovalSession{{ID: "one", SpaceID: f.root.DefaultSpaceID}}}
	f.service.SetWorkspaceSessions(chats)
	var before, after bool
	f.service.SetLifecycle(func(ctx context.Context, owner, id string, _ projectstate.LifecycleAction) (projectstate.ResourceImpact, error) {
		busy := chats.busy != ""
		r := projectstate.ResourceImpact{Allocated: true, Running: true, Busy: busy, ChatsOnly: busy, Stamp: "clean"}
		if before && !f.service.ProjectActive(ctx, owner, id) || after && !busy {
			r.Stamp = "edited"
		}
		return r, nil
	}, func(context.Context, string, string, projectstate.LifecycleAction) error {
		t.Fatal("released a guest despite a failed precondition")
		return nil
	}, func(context.Context, string, []string, bool) error { return nil })
	for _, phase := range []string{"before", "failure", "after"} {
		before, after = phase == "before", phase == "after"
		chats.busy, chats.closeErr = f.root.DefaultSpaceID, nil
		if phase == "failure" {
			chats.closeErr = errors.New("release unavailable")
		}
		in := projectstate.LifecycleRequest{Action: projectstate.DeleteProject, Name: f.root.Name, Cascade: true}
		send := func() (projectstate.LifecycleView, error) {
			return f.service.Lifecycle(ctx, "alice", f.root.ID, "", in)
		}
		v, err := send()
		if err != nil || len(v.Blockers) != 0 || v.Sessions != 1 || v.Confirmation == "" {
			t.Fatal(v, err)
		}
		in.Confirmation, in.Expires = v.Confirmation, v.Expires
		if _, err := send(); err == nil || !f.service.ProjectActive(ctx, "alice", f.root.ID) || chats.retired != nil ||
			(chats.closed != nil) != after || chats.closeErr != nil && !errors.Is(err, chats.closeErr) {
			t.Fatal(phase, err, chats)
		}
	}
}

func TestDirectProjectDeletionRequiresSeparateConfirmation(t *testing.T) {
	ctx := t.Context()
	f := newFixture(t, "web")
	chats := &sessionRemoval{busy: f.root.DefaultSpaceID, chats: []api.RemovalSession{{ID: "one", SpaceID: f.root.DefaultSpaceID}}}
	f.service.SetWorkspaceSessions(chats)
	state := projectstate.ResourceImpact{Allocated: true, CanDiscard: true, Unverified: true, Stamp: "stopped"}
	attempts := 0
	f.service.SetLifecycle(func(context.Context, string, string, projectstate.LifecycleAction) (projectstate.ResourceImpact, error) {
		return state, nil
	}, func(_ context.Context, owner, id string, action projectstate.LifecycleAction) error {
		if action != projectstate.DiscardProject || owner != "alice" || id != f.root.ID || !slices.Equal(chats.closed, []string{"one"}) {
			t.Fatal("incorrect direct cleanup", owner, id, action, chats)
		}
		attempts++
		if attempts == 1 {
			return errors.New("cleanup interrupted")
		}
		return nil
	}, func(context.Context, string, []string, bool) error { return nil })
	path := "/projects/" + f.root.ID + "/lifecycle"
	in := projectstate.LifecycleRequest{Action: projectstate.DeleteProject, Name: f.root.Name, Cascade: true}
	send := func(input projectstate.LifecycleRequest, code int) (v projectstate.LifecycleView) {
		t.Helper()
		request(t, f.router, "alice", "POST", path, input, code, &v)
		return v
	}
	view := send(in, 200)
	if view.DirectConfirmation == "" || view.DirectConfirmation == view.Confirmation || !slices.Contains(view.Blockers, "checkout") {
		t.Fatal(view)
	}
	preview := in
	in.Direct, in.Confirmation, in.Expires = true, view.DirectConfirmation, view.Expires
	request(t, f.router, "bob", "POST", path, in, 404, nil)
	for _, change := range []func(*projectstate.LifecycleRequest){
		func(v *projectstate.LifecycleRequest) { v.Direct = false },
		func(v *projectstate.LifecycleRequest) { v.Cascade = false },
		func(v *projectstate.LifecycleRequest) { v.Action = projectstate.DiscardProject },
		func(v *projectstate.LifecycleRequest) { v.Confirmation = view.Confirmation },
		func(v *projectstate.LifecycleRequest) { v.Name += " " },
		func(v *projectstate.LifecycleRequest) { v.Expires = 1 },
	} {
		wrong := in
		change(&wrong)
		send(wrong, 409)
	}
	chats.chats[0].ID = "other"
	send(in, 409)
	chats.chats[0].ID = "one"
	for _, blocker := range []string{"team", "runtime"} {
		if blocker == "team" {
			chats.foreign = 1
		} else {
			state.Busy = true
		}
		if v := send(preview, 200); v.DirectConfirmation != "" || !slices.Contains(v.Blockers, blocker) {
			t.Fatal(v)
		}
		send(in, 409)
		chats.foreign, state.Busy = 0, false
	}
	if attempts != 0 || chats.closed != nil || chats.retired != nil || !f.service.ProjectActive(ctx, "alice", f.root.ID) {
		t.Fatal("invalid authorization affected a worker or checkout")
	}
	failed := send(in, 200)
	if !failed.Pending || !failed.Failed || !failed.Direct || failed.Operation == "" || failed.Action != in.Action || chats.retired != nil {
		t.Fatal(failed)
	}
	resume := projectstate.LifecycleRequest{Action: in.Action, Name: in.Name, Cascade: true, Resume: failed.Operation}
	send(resume, 409)
	resume.Direct = true
	state.Busy = true
	send(resume, 409)
	state.Busy = false
	chats.busy = f.root.DefaultSpaceID
	send(resume, 409)
	chats.busy = ""
	done := send(resume, 200)
	if !done.Complete || !done.Direct || done.Name != "" || done.Operation != failed.Operation || !chats.remove ||
		send(in, 200).Operation != done.Operation || attempts != 2 {
		t.Fatal(done, attempts)
	}
}

func TestCascadeProjectDeletesRetainedAndActiveChats(t *testing.T) {
	ctx := t.Context()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "cascade.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	f := newFixtureWithDB(t, db)
	task := f.create(api.SpaceInput{Name: "Task"})
	chats := session.Open(sessiontest.Stores(db, nil), nil, nil, nil)
	f.service.SetWorkspaceSessions(chats)
	for id, space := range map[string]string{"retained": task.ID, "active": f.root.DefaultSpaceID} {
		row := conversationapi.Session{ID: id, SpaceID: space, UserID: "alice", ProjectID: f.root.ID, Status: sessionstate.Running}
		if err := chats.CreateSession(&row); err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&conversationschema.ConversationMessage{ID: "message-" + id, SessionID: id, Content: "saved"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	_, err = f.service.DeleteSpace(ctx, "alice", f.root.ID, task.ID, api.DeleteInput{CloseSessions: true, ExpectedSessionIDs: []string{"retained"}})
	if err != nil {
		t.Fatal(err)
	}
	if row, err := chats.Load("retained"); err != nil || !row.WorkspaceDeleted || row.Status != sessionstate.Closed {
		t.Fatal("missing read-only history", row, err)
	}
	if history, err := chats.Messages("retained", "alice"); err != nil || len(history) != 1 || history[0].Content != "saved" {
		t.Fatal(history, err)
	}
	f.service.SetLifecycle(func(context.Context, string, string, projectstate.LifecycleAction) (projectstate.ResourceImpact, error) {
		return projectstate.ResourceImpact{}, nil
	}, func(_ context.Context, _, _ string, action projectstate.LifecycleAction) error {
		if row, err := chats.Load("active"); err != nil || row.Status != sessionstate.Closed || action != projectstate.DeleteProject {
			t.Fatal("guest release before chat closure", row, err)
		}
		return nil
	}, func(_ context.Context, id string, sessions []string, remove bool) error {
		if !remove || id != f.root.ID || !slices.Equal(sessions, []string{"active", "retained"}) {
			t.Fatal("wrong preview cleanup scope", sessions)
		}
		return nil
	})
	path := "/projects/" + f.root.ID + "/lifecycle"
	in := projectstate.LifecycleRequest{Action: projectstate.DeleteProject, Name: f.root.Name}
	var blocked, preview, done projectstate.LifecycleView
	request(t, f.router, "alice", "POST", path, in, 200, &blocked)
	if !slices.Contains(blocked.Blockers, "sessions") {
		t.Fatal(blocked)
	}
	in.Cascade = true
	request(t, f.router, "alice", "POST", path, in, 200, &preview)
	if preview.Sessions != 2 || len(preview.Blockers) != 0 {
		t.Fatal(preview)
	}
	in.Confirmation, in.Expires = preview.Confirmation, preview.Expires
	request(t, f.router, "alice", "POST", path, in, 200, &done)
	if !done.Complete || done.Name != "" || done.Operation == "" {
		t.Fatal(done)
	}
	for _, model := range []any{&store.Project{}, &store.TaskSpace{}, &conversationschema.Conversation{}, &conversationschema.ConversationMessage{}} {
		var n int64
		if err := db.Unscoped().Model(model).Count(&n).Error; err != nil || n != 0 {
			t.Fatalf("remaining %T rows=%d err=%v", model, n, err)
		}
	}
}
