package projects_test

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

type sessionRemoval struct {
	closed           []string
	closeErr         error
	foreign          int
	user, project    string
	checked, retired []string
	remove, fail     bool
	busy             string
	afterCheck       func()
	chats            []api.RemovalSession
}

func (r *sessionRemoval) PreviewWorkspaceSessions(_ context.Context, user, project string, scope api.RemovalScope) ([]api.RemovalSession, error) {
	r.user, r.project = user, project
	rows := make([]api.RemovalSession, 0)
	for _, chat := range r.chats {
		if scope.WholeProject || slices.Contains(scope.SpaceIDs, chat.SpaceID) {
			rows = append(rows, chat)
		}
	}
	return rows, nil
}

func (r *sessionRemoval) CloseWorkspaceSessions(ctx context.Context, user, project string, scope api.RemovalScope, expected []string) error {
	if database.InTransaction(ctx) || expected == nil {
		return errors.New("missing confirmation or closing in transaction")
	}
	rows, _ := r.PreviewWorkspaceSessions(ctx, user, project, scope)
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	if !slices.Equal(slices.Sorted(slices.Values(ids)), slices.Sorted(slices.Values(expected))) {
		return errors.New("unexpected selection")
	}
	if r.closeErr != nil {
		return r.closeErr
	}
	r.closed = ids
	if slices.Contains(scope.SpaceIDs, r.busy) {
		r.busy = ""
	}
	return r.CheckWorkspaceSessions(ctx, user, project, scope)
}

func (r *sessionRemoval) CheckWorkspaceSessions(_ context.Context, user, project string, scope api.RemovalScope) error {
	ids := scope.SpaceIDs
	r.user, r.project, r.checked = user, project, ids
	if slices.Contains(ids, r.busy) {
		return apperr.New(http.StatusConflict, apperr.RequestConflict, "active conversation", nil)
	}
	if r.afterCheck != nil {
		r.afterCheck()
	}
	return nil
}

func (r *sessionRemoval) RetireWorkspaceSessions(_ context.Context, user, project string, scope api.RemovalScope, remove bool) error {
	ids := scope.SpaceIDs
	if r.fail || user != r.user || project != r.project || !slices.Equal(ids, r.checked) {
		return errors.New("retirement failed")
	}
	r.retired, r.remove = ids, remove
	return nil
}

func TestWorkspaceRemovalPreviewIncludesIsolatedWorkspacesWithoutSandbox(t *testing.T) {
	f := newFixture(t)
	task := f.create(api.SpaceInput{Name: "Task"})
	review := f.create(api.SpaceInput{Name: "Independent", SourceSpaceID: task.ID, Isolated: true})
	qa := f.create(api.SpaceInput{Name: "QA", SourceSpaceID: review.ID, Isolated: true})
	other := f.create(api.SpaceInput{Name: "Outside"})
	svc := projects.New(f.db, nil, nil, nil)
	router := httpHandler(svc)
	route := f.spaces() + "/" + task.ID + "/removal-preview"
	request(t, router, "alice", "GET", route, nil, 503, nil)
	sessions := &sessionRemoval{busy: review.ID, chats: []api.RemovalSession{
		{ID: "task", SpaceID: task.ID, Title: "Task chat"},
		{ID: "review", SpaceID: review.ID, Title: "Independent chat"},
		{ID: "qa", SpaceID: qa.ID, Title: "QA chat"},
		{ID: "other", SpaceID: other.ID, Title: "Unrelated"},
	}}
	svc.SetWorkspaceSessions(sessions)
	request(t, router, "", "GET", route, nil, 401, nil)
	request(t, router, "bob", "GET", route, nil, 404, nil)
	request(t, router, "alice", "GET", f.spaces()+"/missing/removal-preview", nil, 404, nil)
	request(t, router, "alice", "GET", f.spaces()+"/"+f.root.DefaultSpaceID+"/removal-preview", nil, 400, nil)
	var preview api.RemovalPreview
	request(t, router, "alice", "GET", route, nil, 200, &preview)
	if !slices.Equal(preview.Sessions, sessions.chats[:3]) || sessions.user != "alice" || sessions.project != f.root.ID ||
		sessions.checked != nil || sessions.retired != nil {
		t.Fatalf("wrong preview: %+v, calls %+v", preview, sessions)
	}
	sessions.chats = nil
	request(t, router, "alice", "GET", route, nil, 200, &preview)
	if preview.Sessions == nil || len(preview.Sessions) != 0 {
		t.Fatalf("missing empty session list: %+v", preview)
	}
}

func TestWorkspaceRemovalRequiresConfirmedChatIDs(t *testing.T) {
	f := newFixture(t)
	task := f.create(api.SpaceInput{Name: "Task"})
	other := f.create(api.SpaceInput{Name: "Other"})
	path := f.path(task.ID)
	route := f.spaces() + "/" + task.ID + "/delete"
	sessions := &sessionRemoval{chats: []api.RemovalSession{
		{ID: "one", SpaceID: task.ID}, {ID: "two", SpaceID: task.ID}, {ID: "three", SpaceID: other.ID},
	}}
	f.service.SetWorkspaceSessions(sessions)
	for _, expected := range [][]string{{}, {"one"}, {"one", "one"}, {"one", "three"}, {"one", "two", "three"}} {
		body := api.DeleteInput{DeleteSessions: true, ExpectedSessionIDs: expected}
		request(t, f.router, "alice", "POST", route, body, 409, nil)
	}
	body := api.DeleteInput{DeleteSessions: true, ExpectedSessionIDs: []string{"two", "one"}}
	// A conversation can also appear during sandbox startup. The second
	// check must catch it before deleting any worktree or chat.
	checks := 0
	sessions.afterCheck = func() {
		checks++
		if checks == 2 {
			sessions.chats = append(sessions.chats, api.RemovalSession{ID: "new", SpaceID: task.ID})
		}
	}
	request(t, f.router, "alice", "POST", route, body, 409, nil)
	if _, err := os.Stat(path); err != nil || sessions.retired != nil || checks != 2 {
		t.Fatal("stale confirmation caused removal")
	}
	if loc, err := f.service.Resolve(t.Context(), "alice", f.root.ID, task.ID); err != nil || !loc.Ready {
		t.Fatalf("stale confirmation left a removal pending: %+v %v", loc, err)
	}
	// No stale nonempty set can start a new removal.
	request(t, f.router, "alice", "POST", route, body, 409, nil)
	var preview api.RemovalPreview
	request(t, f.router, "alice", "GET", f.spaces()+"/"+task.ID+"/removal-preview", nil, 200, &preview)
	if !slices.Equal(preview.Sessions, append(slices.Clone(sessions.chats[:2]), sessions.chats[3])) {
		t.Fatalf("pending preview: %+v", preview)
	}
	// A lost retirement acknowledgement can leave an empty selection on retry.
	body.ExpectedSessionIDs = append(body.ExpectedSessionIDs, "new")
	sessions.fail = true
	request(t, f.router, "alice", "POST", route, body, 500, nil)
	sessions.chats = sessions.chats[2:3]
	sessions.fail = false
	request(t, f.router, "alice", "POST", route, body, 200, nil)
	if !sessions.remove || !slices.Equal(sessions.retired, []string{task.ID}) {
		t.Fatalf("incorrect retirement scope: %+v", sessions)
	}
	// An expected list is irrelevant when retaining conversation history.
	keep := api.DeleteInput{ExpectedSessionIDs: []string{}}
	request(t, f.router, "alice", "POST", f.spaces()+"/"+other.ID+"/delete", keep, 200, nil)
	if sessions.remove || !slices.Equal(sessions.retired, []string{other.ID}) {
		t.Fatalf("unexpected chat deletion: %+v", sessions)
	}
}

func TestWorkspaceRemovalPreservesOtherTasksAndBranches(t *testing.T) {
	f := newFixture(t, "web")
	in := api.SpaceInput{RequestID: uuid.NewString(), Name: "Feature"}
	task := f.create(in)
	unmerged := f.commit(task.ID, "web", "123")
	other := f.create(api.SpaceInput{Name: "Kept"})
	review := f.create(api.SpaceInput{Name: "Review", SourceSpaceID: other.ID, Isolated: true})
	otherPath := f.path(other.ID, "web", "price.txt")
	write(t, otherPath, "unsaved edit in another task")
	taskPath := f.path(task.ID)
	loc, err := f.service.Resolve(t.Context(), "alice", f.root.ID, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	remove := f.spaces() + "/" + task.ID + "/delete"
	request(t, f.router, "alice", "POST", remove, "{}", 503, nil)
	sessions := &sessionRemoval{busy: other.ID}
	f.service.SetWorkspaceSessions(sessions)
	request(t, f.router, "bob", "POST", remove, "{}", 404, nil)
	request(t, f.router, "alice", "POST", f.spaces()+"/"+f.root.DefaultSpaceID+"/delete", "{}", 400, nil)
	request(t, f.router, "alice", "POST", remove, `{"force":true}`, 400, nil)
	request(t, f.router, "alice", "POST", remove, api.DeleteInput{DeleteTask: true, ExpectedSpaceIDs: []string{task.ID, other.ID, review.ID}}, 409, nil)
	if _, err := os.Stat(taskPath); err != nil || sessions.retired != nil {
		t.Fatal("accepted a removal containing a different task")
	}
	var got api.Project
	request(t, f.router, "alice", "POST", remove, "{}", 200, &got)
	if len(got.Spaces) != 3 || got.Spaces[1].ID != other.ID || got.Spaces[1].TaskID != other.TaskID ||
		got.Spaces[2].ID != review.ID || got.Spaces[2].TaskID != other.TaskID {
		t.Fatalf("wrong task assignment %+v", got)
	}
	if sessions.user != "alice" || sessions.project != f.root.ID || !slices.Equal(sessions.retired, []string{task.ID}) || sessions.remove {
		t.Fatalf("wrong session scope: %+v", sessions)
	}
	if _, err := os.Stat(taskPath); !os.IsNotExist(err) || read(t, otherPath) != "unsaved edit in another task" {
		t.Fatalf("wrong directory removed: %v", err)
	}
	if sha := f.git(f.path("", "web"), "rev-parse", "refs/heads/"+task.Repos[0].Branch); sha != unmerged {
		t.Fatal("unmerged commit lost", sha)
	}
	if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb); err != nil {
		t.Fatal(err)
	}
	// A late retry on a fresh service cannot resurrect a deleted checkout.
	restarted := httpHandler(projects.New(f.db, f.repositories, f.acquire, nil))
	request(t, restarted, "alice", "POST", f.spaces(), in, 409, nil)
	request(t, restarted, "alice", "POST", f.spaces()+"/"+task.ID+"/retry", "{}", 404, nil)
	if _, err := os.Stat(taskPath); !os.IsNotExist(err) {
		t.Fatal("retry recreated deleted worktree")
	}
	request(t, f.router, "alice", "POST", remove, "{}", 404, nil)
	err = f.db.Transaction(func(tx *gorm.DB) error {
		return f.service.LockSession(database.WithTx(t.Context(), tx), "alice", loc)
	})
	status(t, err, 404)
}

func forWorkspaceDatabases(t *testing.T, run func(*testing.T, *gorm.DB)) {
	t.Helper()
	t.Run(string(databasetest.SQLiteDriver), func(t *testing.T) {
		run(t, projectDB(t))
	})
	for _, backend := range []struct {
		driver config.DatabaseDriver
		dsn    func(*testing.T) string
	}{
		{config.DatabaseDriverMySQL, databasetest.MySQLDSN},
		{config.DatabaseDriverPostgres, databasetest.PostgresDSN},
	} {
		t.Run(string(backend.driver), func(t *testing.T) {
			cfg := config.DatabaseConfig{Driver: backend.driver, DSN: backend.dsn(t)}
			db, err := databasetest.OpenWithFiles(cfg, filepath.Join(t.TempDir(), "files"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = database.Close(db) })
			run(t, db)
		})
	}
}

func TestWorkspaceAdmissionHoldsLockUntilCommit(t *testing.T) {
	forWorkspaceDatabases(t, checkWorkspaceAdmissionLock)
}

// Bound a competing removal's lock wait while admission holds its transaction.
func limitRemovalLockWait(conn *gorm.DB) error {
	timeout := map[config.DatabaseDriver]string{
		databasetest.SQLiteDriver:     "PRAGMA busy_timeout = 0",
		config.DatabaseDriverMySQL:    "SET SESSION innodb_lock_wait_timeout = 1",
		config.DatabaseDriverPostgres: "SET lock_timeout = '100ms'",
	}
	return conn.Exec(timeout[config.DatabaseDriver(conn.Name())]).Error
}

func checkWorkspaceAdmissionLock(t *testing.T, db *gorm.DB) {
	f := newFixtureWithDB(t, db)
	space := f.create(api.SpaceInput{Name: "Concurrent"})
	loc, err := f.service.Resolve(t.Context(), "alice", f.root.ID, space.ID)
	if err != nil {
		t.Fatal(err)
	}
	err = f.db.Connection(func(conn *gorm.DB) error {
		if err := limitRemovalLockWait(conn); err != nil {
			return err
		}
		remover := projects.New(conn, f.repositories, f.acquire, nil)
		remover.SetWorkspaceSessions(new(sessionRemoval))
		remove := func() error {
			_, err := remover.DeleteSpace(t.Context(), "alice", f.root.ID, space.ID, api.DeleteInput{})
			return err
		}
		err := f.db.Transaction(func(tx *gorm.DB) error {
			if err := f.service.LockSession(database.WithTx(t.Context(), tx), "alice", loc); err != nil {
				return err
			}
			if err := remove(); err == nil {
				return errors.New("workspace removal bypassed an uncommitted session admission")
			}
			return nil
		})
		if err != nil {
			return err
		}
		return remove()
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceRemovalRechecksSessionsAcrossControllers(t *testing.T) {
	forWorkspaceDatabases(t, checkWorkspaceRemovalAcrossControllers)
}

func checkWorkspaceRemovalAcrossControllers(t *testing.T, db *gorm.DB) {
	f := newFixtureWithDB(t, db, "web")
	space := f.create(api.SpaceInput{Name: "Concurrent"})
	path := f.path(space.ID, "web", "price.txt")
	publisher := projects.New(f.db, f.repositories, f.acquire, nil)
	loc, err := publisher.Resolve(t.Context(), "alice", f.root.ID, space.ID)
	if err != nil {
		t.Fatal(err)
	}
	admit := func() error {
		return f.db.Transaction(func(tx *gorm.DB) error {
			return publisher.LockSession(database.WithTx(t.Context(), tx), "alice", loc)
		})
	}
	sessions := new(sessionRemoval)
	f.service.SetWorkspaceSessions(sessions)
	// Hold the sandbox wake after preflight while another controller commits
	// an admission. Use the same row lock as a real session publication.
	waking, ready := make(chan struct{}), make(chan struct{})
	remover := projects.New(db, f.repositories, func(ctx context.Context, user, project string, repos []reporef.SessionRepo) (worktree.Client, func(), error) {
		close(waking)
		select {
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		case <-ready:
			return f.acquire(ctx, user, project, repos)
		}
	}, nil)
	remover.SetWorkspaceSessions(sessions)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := remover.DeleteSpace(ctx, "alice", f.root.ID, space.ID, api.DeleteInput{})
		done <- err
	}()
	select {
	case <-waking:
	case err := <-done:
		t.Fatalf("removal returned before sandbox wake: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := admit(); err != nil {
		t.Fatal(err)
	}
	sessions.busy = space.ID
	close(ready)
	status(t, <-done, 409)
	if sessions.retired != nil || read(t, path) != "100\n" {
		t.Fatal("removed a checkout after a concurrent admission")
	}
	// No destructive work began, so the workspace must remain usable.
	if err := admit(); err != nil {
		t.Fatalf("failed recheck blocked admission: %v", err)
	}
	list, err := publisher.List(t.Context(), "alice")
	if err != nil || len(list) != 1 || len(list[0].Spaces) != 2 || list[0].Spaces[1].RemovalPending || !list[0].Spaces[1].Ready {
		t.Fatalf("failed recheck left a removal pending: %+v %v", list, err)
	}
	sessions.busy = ""
	request(t, f.router, "alice", "POST", f.spaces()+"/"+space.ID+"/delete", "{}", 200, nil)
	status(t, admit(), 404)
}

func TestWorkspaceRemovalPreflightsEntireTask(t *testing.T) {
	f := newFixture(t, "web", "api")
	sessions := new(sessionRemoval)
	f.service.SetWorkspaceSessions(sessions)
	task := f.create(api.SpaceInput{Name: "First", Repos: []api.Pick{{RepositoryID: "web"}, {RepositoryID: "extra"}}})
	review := f.create(api.SpaceInput{Name: "Second", SourceSpaceID: task.ID, Isolated: true})
	qa := f.create(api.SpaceInput{Name: "Third", SourceSpaceID: review.ID, Isolated: true})
	peer := f.create(api.SpaceInput{Name: "Other task"})
	dirs := []string{f.path(task.ID), f.path(review.ID), f.path(qa.ID)}
	for _, repository := range []string{"web", "extra"} {
		if _, err := f.service.ConfigureSetup(t.Context(), "alice", f.root.ID, api.SetupConfig{RepositoryID: repository, Script: new("echo setup")}); err != nil {
			t.Fatal(err)
		}
	}
	route := f.spaces() + "/" + task.ID + "/delete"
	for _, ids := range [][]string{{task.ID, review.ID}, {task.ID, review.ID, review.ID}, {task.ID, review.ID, peer.ID}} {
		request(t, f.router, "alice", "POST", route, api.DeleteInput{DeleteTask: true, ExpectedSpaceIDs: ids}, 409, nil)
	}
	request(t, f.router, "alice", "POST", route, `{"expectedSpaceIds":[]}`, 409, nil)
	if sessions.checked != nil {
		t.Fatal("acted on stale selection")
	}
	sessions.chats = []api.RemovalSession{{ID: "qa", SpaceID: qa.ID}, {ID: "unrelated", SpaceID: peer.ID}}
	body := api.DeleteInput{DeleteTask: true, DeleteSessions: true, ExpectedSpaceIDs: []string{qa.ID, review.ID, task.ID},
		ExpectedSessionIDs: []string{}}
	request(t, f.router, "alice", "POST", route, body, 409, nil)
	body.ExpectedSessionIDs = []string{"qa"}
	blocked := func() {
		t.Helper()
		request(t, f.router, "alice", "POST", route, body, 409, nil)
		if sessions.retired != nil || read(t, filepath.Join(dirs[0], "web", "price.txt")) != "100\n" {
			t.Fatal("partial removal before preflight completed")
		}
	}
	last := f.path(qa.ID, "extra")
	for _, name := range []string{filepath.Join(dirs[2], "loose"), filepath.Join(last, ".env"), filepath.Join(last, "untracked")} {
		write(t, name, "important")
		blocked()
		if read(t, name) != "important" {
			t.Fatal("deleted local data")
		}
		if err := os.Remove(name); err != nil {
			t.Fatal(err)
		}
	}
	f.git(last, "update-index", "--assume-unchanged", "price.txt")
	write(t, filepath.Join(last, "price.txt"), "dirty")
	blocked()
	f.git(last, "update-index", "--no-assume-unchanged", "price.txt")
	blocked()
	f.git(last, "add", "price.txt")
	blocked()
	f.git(last, "restore", "--staged", "--worktree", "price.txt")
	f.git(last, "worktree", "lock", last)
	blocked()
	f.git(last, "worktree", "unlock", last)
	write(t, filepath.Join(last, ".gitignore"), ".env\nnode_modules/\n")
	f.git(last, "commit", "-am", "cache exclusion")
	if err := os.Mkdir(filepath.Join(last, "node_modules"), 0700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(last, "node_modules", "cache"), "regenerable")
	var got api.Project
	request(t, f.router, "alice", "POST", route, body, 200, &got)
	if !sessions.remove || !slices.Equal(sessions.retired, []string{task.ID, review.ID, qa.ID}) || len(got.Spaces) != 2 || got.Spaces[1].ID != peer.ID {
		t.Fatalf("task removal targeted wrong set: %+v %+v", got, sessions)
	}
	for _, dir := range dirs {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatalf("workspace still present: %s", dir)
		}
	}
	if len(got.SetupScripts) != 1 || got.SetupScripts["web"] != "echo setup" {
		t.Fatalf("unreferenced script retained: %+v", got.SetupScripts)
	}
	refs := projects.NewRepositoryReferences(f.db)
	if err := refs.CheckRepositoryRemoval(t.Context(), "extra", "alice"); err != nil {
		t.Fatal(err)
	}
	status(t, refs.CheckRepositoryRemoval(t.Context(), "web", "alice"), 409)
}

func TestWorkspaceRemovalDoesNotFollowLinksAndCanResume(t *testing.T) {
	f := newFixture(t)
	sessions := &sessionRemoval{fail: true}
	f.service.SetWorkspaceSessions(sessions)
	space := f.create(api.SpaceInput{Name: "Empty"})
	path := f.path(space.ID)
	route := f.spaces() + "/" + space.ID + "/delete"
	outside := t.TempDir()
	write(t, filepath.Join(outside, "keep"), "outside")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, path); err != nil {
		t.Fatal(err)
	}
	request(t, f.router, "alice", "POST", route, "{}", 409, nil)
	if read(t, filepath.Join(outside, "keep")) != "outside" {
		t.Fatal("followed symlink")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	request(t, f.router, "alice", "POST", route, "{}", 500, nil)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("expected directory cleanup before interrupted history retirement")
	}
	svc := projects.New(f.db, f.repositories, f.acquire, nil)
	sessions.fail = false
	svc.SetWorkspaceSessions(sessions)
	if err := svc.Validate(t.Context(), "alice", f.root.ID, f.sb); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Resolve(t.Context(), "alice", f.root.ID, space.ID)
	status(t, err, 409)
	list, err := svc.List(t.Context(), "alice")
	if err != nil || len(list) != 1 || len(list[0].Spaces) != 2 || !list[0].Spaces[1].RemovalPending || list[0].Spaces[1].Ready {
		t.Fatalf("lost interrupted state: %+v %v", list, err)
	}
	router := httpHandler(svc)
	request(t, router, "alice", "POST", route, `{"deleteSessions":true,"expectedSessionIds":[]}`, 409, nil)
	request(t, router, "alice", "POST", route, "{}", 200, nil)
	if sessions.remove || !slices.Equal(sessions.retired, []string{space.ID}) {
		t.Fatalf("wrong retry %+v", sessions)
	}
}

func TestWorkspaceRemovalChecksIgnoredSetupCopies(t *testing.T) {
	f := newFixture(t, "web")
	f.service.SetWorkspaceSessions(new(sessionRemoval))
	base := f.path("", "web")
	write(t, filepath.Join(f.remote("web"), ".gitignore"), ".env\nconfig/\n")
	f.git(f.remote("web"), "commit", "-am", "ignore config")
	write(t, filepath.Join(base, ".worktreeinclude"), ".env\nconfig/\n")
	write(t, filepath.Join(base, ".env"), "original")
	if err := os.Mkdir(filepath.Join(base, "config"), 0700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(base, "config", "settings"), "defaults")
	task := f.create(api.SpaceInput{Name: "Config"})
	route := f.spaces() + "/" + task.ID + "/delete"
	tree := f.path(task.ID, "web")
	if read(t, filepath.Join(tree, ".env")) != "original" || read(t, filepath.Join(tree, "config", "settings")) != "defaults" {
		t.Fatal("expected setup copies")
	}
	write(t, filepath.Join(tree, "config", "settings"), "edited")
	request(t, f.router, "alice", "POST", route, "{}", 409, nil)
	if read(t, filepath.Join(tree, "config", "settings")) != "edited" {
		t.Fatal("lost edited configuration")
	}
	write(t, filepath.Join(tree, "config", "settings"), "defaults")
	write(t, filepath.Join(tree, "config", "extra"), "local only")
	request(t, f.router, "alice", "POST", route, "{}", 409, nil)
	if err := os.Remove(filepath.Join(tree, "config", "extra")); err != nil {
		t.Fatal(err)
	}
	request(t, f.router, "alice", "POST", route, "{}", 200, nil)
	if read(t, filepath.Join(base, "config", "settings")) != "defaults" || read(t, filepath.Join(base, ".env")) != "original" {
		t.Fatal("changed the base during removal")
	}
}

func TestWorkspaceRemovalRequiresExplicitScopeForDestructiveOptions(t *testing.T) {
	f := newFixture(t)
	task := f.create(api.SpaceInput{Name: "Task"})
	review := f.create(api.SpaceInput{Name: "Review", SourceSpaceID: task.ID, Isolated: true})
	route := f.spaces() + "/" + task.ID + "/delete"
	sessions := &sessionRemoval{chats: []api.RemovalSession{{ID: "one", SpaceID: task.ID}}}
	f.service.SetWorkspaceSessions(sessions)
	for _, body := range []string{
		`{"deleteTask":true}`, `{"deleteTask":true,"expectedSpaceIds":null}`,
		`{"deleteSessions":true}`, `{"deleteSessions":true,"expectedSessionIds":null}`,
		`{"deleteTask":true,"deleteSessions":true,"expectedSessionIds":["one"]}`,
	} {
		request(t, f.router, "alice", "POST", route, body, 409, nil)
	}
	if sessions.checked != nil || sessions.retired != nil {
		t.Fatal("incomplete confirmation reached session handling")
	}
	sessions.chats = nil
	request(t, f.router, "alice", "POST", route, api.DeleteInput{
		DeleteTask: true, DeleteSessions: true, ExpectedSpaceIDs: []string{task.ID, review.ID}, ExpectedSessionIDs: []string{},
	}, 200, nil)
	if !sessions.remove || !slices.Equal(sessions.retired, []string{task.ID, review.ID}) {
		t.Fatalf("wrong scope after explicit confirmation: %+v", sessions)
	}
}

func TestDeletingIntermediateCopyPreservesTaskAndNextCopy(t *testing.T) {
	f := newFixture(t, "web")
	task := f.create(api.SpaceInput{Name: "Implementation"})
	review := f.create(api.SpaceInput{Name: "Review", Isolated: true, SourceSpaceID: task.ID})
	qa := f.create(api.SpaceInput{Name: "QA", Isolated: true, SourceSpaceID: review.ID})
	if !review.Ready || !qa.Ready || task.TaskID != qa.TaskID {
		t.Fatal("could not prepare the handoff chain")
	}
	write(t, f.path(qa.ID, "web", "notes"), "local")
	sessions := &sessionRemoval{busy: qa.ID}
	f.service.SetWorkspaceSessions(sessions)
	remove := f.spaces() + "/" + review.ID + "/delete"
	var got api.Project
	request(t, f.router, "alice", "POST", remove, "{}", 200, &got)
	if len(got.Spaces) != 3 || !slices.Equal(sessions.retired, []string{review.ID}) {
		t.Fatal("removed a workspace outside the selection", sessions.retired)
	}
	if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{task.ID, qa.ID} {
		loc, err := f.service.Resolve(t.Context(), "alice", f.root.ID, id)
		if err != nil || !loc.Ready || loc.TaskID != task.TaskID {
			t.Fatalf("lost task membership of %s: %+v %v", id, loc, err)
		}
	}
	next := f.create(api.SpaceInput{Name: "Retest", Isolated: true, SourceSpaceID: qa.ID})
	if !next.Ready || next.TaskID != task.TaskID || read(t, f.path(qa.ID, "web", "notes")) != "local" {
		t.Fatal("could not hand off from the surviving copy")
	}
	assertNoCheckout(t, f.path(next.ID, "web", "notes"))
}
