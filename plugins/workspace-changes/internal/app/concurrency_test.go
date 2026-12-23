package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
	"github.com/cocofhu/grasp/plugins/workspace-changes/internal/store"
)

type pausedCapture struct {
	reviewGitFixture
	started, release chan struct{}
}

func (f *pausedCapture) CaptureWorkspaceTrees(ctx context.Context, _ []worktree.Query) ([]worktree.Snapshot, error) {
	close(f.started)
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-f.release:
	}
	return []worktree.Snapshot{f.after}, nil
}

func TestConcurrentWorkspaceCaptures(t *testing.T) {
	t.Run("sqlite", func(t *testing.T) { checkWorkspaceCaptures(t, databasetest.TemporarySQLite(t)) })
	for driver, dsn := range map[config.DatabaseDriver]func(*testing.T) string{
		config.DatabaseDriverMySQL: databasetest.MySQLDSN, config.DatabaseDriverPostgres: databasetest.PostgresDSN,
	} {
		t.Run(string(driver), func(t *testing.T) {
			db, err := databasetest.OpenWithFiles(config.DatabaseConfig{Driver: driver, DSN: dsn(t)}, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = database.Close(db) })
			checkWorkspaceCaptures(t, db)
		})
	}
}

func checkWorkspaceCaptures(t *testing.T, db *gorm.DB) {
	t.Helper()
	for _, initial := range []bool{true, false} {
		name := "late result"
		if initial {
			name = "initial baseline"
		}
		t.Run(name, func(t *testing.T) {
			exerciseCaptures(t, db, name, initial)
		})
	}
}

func exerciseCaptures(t *testing.T, db *gorm.DB, name string, initial bool) {
	t.Helper()
	a, b := New(db, 0, testOwners(db)), New(db, 0, testOwners(db))
	scope := changesapi.Scope{SpaceID: name, Workspace: name, Repos: []changesapi.Repo{{RepoDirName: "repo"}}}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	fixture := func(ref string) reviewGitFixture { return reviewGitFixture{after: worktree.Snapshot{Ref: ref}} }
	first := &pausedCapture{fixture("older"), make(chan struct{}), make(chan struct{})}
	second := fixture("newer")
	if !initial {
		original := fixture("base")
		a.Initialize(ctx, &original, scope)
	}
	run := func(s *Service, git worktree.Snapshots) <-chan struct{} {
		done := make(chan struct{})
		go func() {
			defer close(done)
			if initial {
				s.Initialize(ctx, git, scope)
			} else {
				s.Finish(ctx, git, scope)
			}
		}()
		return done
	}
	doneA := run(a, first)
	select {
	case <-first.started:
	case <-ctx.Done():
		t.Fatal("first capture never reached Git")
	}
	doneB := run(b, &second)
	if initial {
		select {
		case <-doneB:
			t.Error("second writer admitted before the first baseline")
		case <-time.After(120 * time.Millisecond):
		}
	} else {
		select {
		case <-doneB:
		case <-ctx.Done():
			t.Error("capture held a transaction over Git")
		}
	}
	close(first.release)
	<-doneA
	<-doneB
	want := "newer"
	if initial {
		want = "older"
	}
	latest, err := selectLatest(b.comparisons(db, scope, scope.Workspace))
	if err != nil || latest.Repos[0].To != want {
		t.Fatalf("want %s, got %+v (%v)", want, latest, err)
	}
}

func TestBaselinePinsBelongToOneWorktree(t *testing.T) {
	git := localWorkspaceGit(t)
	root := t.TempDir()
	base := filepath.Join(root, "base")
	git(root, "init", "-b", "main", base)
	git(base, "commit", "--allow-empty", "-m", "start")
	git(base, "worktree", "add", "-b", "topic", filepath.Join(root, "repo"))
	scope := changesapi.Scope{SpaceID: "child"}
	query := baselineQuery(scope, "repo", "")
	sb := &WorkspaceGit{Guest: &gateway.Sandbox{WorkspaceDir: root}}
	trees, err := sb.CaptureWorkspaceTrees(t.Context(), []worktree.Query{query})
	if err != nil || len(trees) != 1 || trees[0].Unavailable {
		t.Fatalf("capture %v %v", trees, err)
	}
	if got := git(filepath.Join(root, "repo"), "rev-parse", query.Pin); got != trees[0].Ref {
		t.Fatal("missing worktree pin")
	}
	git(base, "worktree", "remove", "--", filepath.Join(root, "repo"))
	if got := git(base, "for-each-ref", "--format=%(refname)", query.Pin); got != "" {
		t.Fatalf("orphaned pin %s", got)
	}
	if git(base, "rev-parse", "topic") != git(base, "rev-parse", "main") {
		t.Fatal("branch changed")
	}
}

func TestLostInitialWriterCannotPublishAfterAbandonment(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	svc := New(db, 0, testOwners(db))
	scope := changesapi.Scope{SpaceID: "abandoned"}
	row := store.WorkspaceChangeBaseline{SpaceID: scope.SpaceID, Capturing: true, Revision: 1}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, err := svc.awaitBaseline(ctx, scope); err == nil {
		t.Fatal("expected timeout waiting for dead owner")
	}
	row.Capturing = false
	row.Trees = changesapi.Trees{"repo": {Ref: "late"}}
	if saved, err := svc.finishInitial(t.Context(), scope, &row); saved || err != nil {
		t.Fatalf("late write accepted: %t, %v", saved, err)
	}
	live, err := svc.awaitBaseline(t.Context(), scope)
	if err != nil || live.Capturing || len(live.Trees) > 0 {
		t.Fatalf("abandoned baseline: %+v %v", live, err)
	}
}
