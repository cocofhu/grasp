package projects_test

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
)

func (f *fixture) remote(repo string) string {
	f.t.Helper()
	return f.git(f.workspace, "ls-remote", "--get-url", f.repositories[repo].RepoURL)
}

func (f *fixture) advance(repo, price string) string {
	f.t.Helper()
	remote := f.remote(repo)
	write(f.t, filepath.Join(remote, "price.txt"), price+"\n")
	f.git(remote, "commit", "-am", "upstream")
	return f.git(remote, "rev-parse", "HEAD")
}

func TestNewChatRefreshesSelectedSourceWithoutCopyingTheParent(t *testing.T) {
	f := newProjectFixture(t, projectDB(t))
	remote := f.remote("web")
	f.git(remote, "switch", "-c", "master")
	first := f.advance("web", "101")
	request(t, f.router, "alice", "POST", "/projects", api.ProjectInput{Name: "Shop", RequestID: uuid.NewString(),
		Repos: []reporef.RepoChoice{{RepositoryID: "web", Branch: "master"}}}, 200, &f.root)
	task := f.create(api.SpaceInput{Name: "Work"})
	if !task.Ready || task.Repos[0].BaseSHA != first {
		t.Fatalf("wrong branch: %+v", task)
	}
	dir := f.path(task.ID, "web")
	f.git(dir, "switch", "-c", "feature/first")
	local := f.commit(task.ID, "web", "999")
	write(t, filepath.Join(dir, "price.txt"), "draft")
	f.git(dir, "add", "price.txt")
	write(t, filepath.Join(dir, "price.txt"), "unstaged")
	write(t, f.path(task.ID, "scratch"), "private")
	f.git(dir, "init", "nested")
	before := f.git(dir, "status", "--porcelain")
	second := f.advance("web", "102")
	in := api.SpaceInput{Name: "Next", RequestID: uuid.NewString(), SourceSpaceID: task.ID, Isolated: true}
	next := f.create(in)
	if !next.Ready || next.TaskID != task.TaskID || next.ID == task.ID || next.Repos[0].BaseSHA != second {
		t.Fatalf("new chat: %+v", next)
	}
	if f.git(f.path("", "web"), "rev-parse", "HEAD") != second || f.git(f.path(next.ID, "web"), "rev-parse", "HEAD") != second ||
		f.git(f.path(next.ID, "web"), "status", "--porcelain") != "" || read(t, f.path(next.ID, "web", "price.txt")) != "102\n" {
		t.Fatal("checkout did not start at clean upstream master")
	}
	assertNoCheckout(t, f.path(next.ID, "scratch"))
	if f.git(dir, "rev-parse", "HEAD") != local || f.git(dir, "status", "--porcelain") != before || read(t, filepath.Join(dir, "price.txt")) != "unstaged" {
		t.Fatal("modified the original chat")
	}
	third := f.advance("web", "103")
	if replay := f.create(in); replay.ID != next.ID || replay.Repos[0].BaseSHA != second || f.git(f.path("", "web"), "rev-parse", "HEAD") != second {
		t.Fatal("replay pulled again or changed the existing worktree")
	}
	another := f.create(api.SpaceInput{Name: "Later", SourceSpaceID: task.ID, Isolated: true})
	if !another.Ready || another.Repos[0].BaseSHA != third || f.git(f.path(next.ID, "web"), "rev-parse", "HEAD") != second {
		t.Fatalf("independent version: %+v", another)
	}
	if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb.WorktreePreflight()); err != nil {
		t.Fatal(err)
	}
}

func TestSourceSyncProtectsLocalChangesAndNeverFallsBackToStaleCode(t *testing.T) {
	for _, tc := range []struct{ mode, want string }{{"dirty", "sourceChanged"}, {"ahead", "sourceChanged"}, {"diverged", "sourceChanged"}, {"offline", "sourceFetchFailed"}, {"switched", "sourceChanged"}} {
		t.Run(tc.mode, func(t *testing.T) {
			f := newFixture(t, "web")
			base := f.path("", "web")
			switch tc.mode {
			case "offline":
				if err := os.Rename(f.remote("web"), filepath.Join(filepath.Dir(f.remote("web")), "offline")); err != nil {
					t.Fatal(err)
				}
			case "switched":
				f.git(base, "switch", "release")
			case "dirty":
				write(t, filepath.Join(base, "price.txt"), "local")
				f.advance("web", "101")
			default:
				f.commit("", "web", "201")
				if tc.mode == "diverged" {
					f.advance("web", "101")
				}
			}
			before, body := f.git(base, "rev-parse", "HEAD"), read(t, filepath.Join(base, "price.txt"))
			child := f.create(api.SpaceInput{Name: "feature"})
			if child.Ready || child.Repos[0].Error != tc.want || f.git(base, "rev-parse", "HEAD") != before || read(t, filepath.Join(base, "price.txt")) != body {
				t.Fatalf("source changed or stale checkout created: %+v", child)
			}
			assertNoCheckout(t, f.path(child.ID, "web"))
		})
	}
}

func TestChatUsesClonedDefaultEvenAfterSourceSwitch(t *testing.T) {
	f := newFixture(t, "web")
	task := f.create(api.SpaceInput{Name: "Parent"})
	base := f.path("", "web")
	f.git(base, "switch", "release")
	next := f.create(api.SpaceInput{Name: "Another", SourceSpaceID: task.ID, Isolated: true})
	if next.Ready || next.Repos[0].Error != api.SourceChanged || f.git(base, "branch", "--show-current") != "release" {
		t.Fatalf("unexpected checkout or Source switch: %+v", next)
	}
}

func TestChatBranchRenameSurvivesRestoreAndRemoval(t *testing.T) {
	f := newFixture(t, "web")
	f.service.SetWorkspaceSessions(new(sessionRemoval))
	task := f.create(api.SpaceInput{Name: "Parent"})
	chat := f.create(api.SpaceInput{Name: "Chat", SourceSpaceID: task.ID, Isolated: true})
	f.git(f.path(chat.ID, "web"), "branch", "-m", "fix/new-name")
	tip := f.commit(chat.ID, "web", "372")
	coldRestoreProjectTo(t, f, filepath.Join(t.TempDir(), "workspace"))
	if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb); err != nil {
		t.Fatal(err)
	}
	if f.git(f.path(chat.ID, "web"), "branch", "--show-current") != "fix/new-name" {
		t.Fatal("restore changed the renamed branch")
	}
	request(t, f.router, "alice", "POST", f.spaces()+"/"+chat.ID+"/delete", "{}", 200, nil)
	if f.git(f.path("", "web"), "rev-parse", "refs/heads/fix/new-name") != tip {
		t.Fatal("removal lost the renamed branch")
	}
}

func TestConcurrentWorktreesRefreshOneSourceCheckout(t *testing.T) {
	f := newFixture(t, "web")
	want := f.advance("web", "203")
	ctx := t.Context()
	var group sync.WaitGroup
	for _, branch := range []string{"chat-a", "chat-b", "chat-c"} {
		group.Go(func() {
			tree := worktree.Tree{SpaceID: uuid.NewString(), RepoDir: "web", URL: f.repositories["web"].RepoURL, Branch: branch}
			got, err := f.sb.PrepareWorktree(ctx, worktree.CheckoutInput{Tree: tree, SourceBranch: "main"})
			if err != nil || !got.Confirmed(tree) || got.BaseSHA != want || got.Branch != branch {
				t.Errorf("concurrent checkout %s: %+v, %v", branch, got, err)
			}
		})
	}
	group.Wait()
	if f.git(f.path("", "web"), "rev-parse", "HEAD") != want {
		t.Fatal("Source did not fast-forward")
	}
}
