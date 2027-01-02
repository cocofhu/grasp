package projects_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/internal/store"
)

func rootInput(repos ...reporef.RepoChoice) api.ProjectInput {
	return api.ProjectInput{Name: "Shop", RequestID: uuid.NewString(), Repos: repos}
}

func TestRootCheckoutCorrectsFailedBranchWithoutRecloningPeers(t *testing.T) {
	f := newProjectFixture(t, projectDB(t))
	ctx := t.Context()
	in := rootInput(reporef.RepoChoice{RepositoryID: "api", Branch: "typo-branch"},
		reporef.RepoChoice{RepositoryID: "web"}, reporef.RepoChoice{RepositoryID: "extra", Branch: "other-typo"})
	request(t, f.router, "alice", "POST", "/projects", in, 200, &f.root)
	root := f.root.Spaces[0]
	if root.Ready || root.Repos[0].Error != "cloneFailed" || !root.Repos[1].Ready || root.Repos[2].Ready {
		t.Fatalf("unexpected initial progress: %+v", root)
	}
	if _, err := os.Lstat(f.path("", "api")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed clone published: %v", err)
	}
	loc, err := f.service.Resolve(ctx, "alice", f.root.ID, "")
	if err != nil || loc.Ready || len(loc.Repos) != 1 || loc.Repos[0].RepositoryID != "web" {
		t.Fatalf("unconfirmed bootstrap: %+v %v", loc, err)
	}
	status(t, f.service.LockSession(ctx, "alice", loc), 409)
	request(t, f.router, "alice", "POST", f.spaces(), api.SpaceInput{RequestID: uuid.NewString(), Name: "too soon"}, 409, nil)
	web := f.path("", "web")
	f.git(web, "switch", "-c", "local")
	write(t, filepath.Join(web, "price.txt"), "private edit")
	write(t, filepath.Join(web, "draft"), "draft")
	retry := f.spaces() + "/" + root.ID + "/retry"
	request(t, f.router, "bob", "POST", retry, "{}", 404, nil)
	for _, body := range []string{
		`{"repos":[{"repositoryId":"web","branch":"release"}]}`,
		`{"exclude":["web"]}`,
		`{"repos":[{"repositoryId":"api","baseRef":"main"}]}`,
		`{"repos":[{"repositoryId":"api","branch":"bad|branch"}]}`,
		`{"exclude":["api"],"repos":[{"repositoryId":"api","branch":"main"}]}`,
	} {
		request(t, f.router, "alice", "POST", retry, body, 400, nil)
	}
	var again api.Space
	request(t, f.router, "alice", "POST", retry, "{}", 200, &again)
	if again.Ready || again.Repos[0].Ready || !again.Repos[1].Ready {
		t.Fatalf("empty retry lost partial state: %+v", again)
	}
	coldRestoreProject(t, f)
	if err := f.service.Validate(ctx, "alice", f.root.ID, f.sb); err != nil {
		t.Fatalf("partial project did not restore: %v", err)
	}
	var ready api.Space
	request(t, f.router, "alice", "POST", retry, `{"repos":[{"repositoryId":"api","branch":"release"}],"exclude":["extra"]}`, 200, &ready)
	if !ready.Ready || len(ready.Repos) != 2 || ready.Repos[0].BaseSHA == "" || ready.Repos[0].Setup != nil ||
		f.git(f.path("", "api"), "branch", "--show-current") != "release" || f.git(f.path("", "api"), "config", "--local", "user.name") != "Tester" {
		t.Fatalf("correction failed: %+v", ready)
	}
	if f.git(web, "branch", "--show-current") != "local" || read(t, filepath.Join(web, "price.txt")) != "private edit" ||
		read(t, filepath.Join(web, "draft")) != "draft" {
		t.Fatal("correcting one clone changed a successful checkout")
	}
	// Restore the fixture's Source checkout before starting another task.
	f.git(web, "restore", "price.txt")
	f.git(web, "switch", "main")
	assertRootSelection(t, f, in)
}

func assertRootSelection(t *testing.T, f *fixture, in api.ProjectInput) {
	t.Helper()
	ctx := t.Context()
	var replay api.Project
	request(t, f.router, "alice", "POST", "/projects", in, 200, &replay)
	if replay.ID != f.root.ID || !replay.Spaces[0].Ready || len(replay.Spaces[0].Repos) != 2 || replay.Spaces[0].Repos[0].Branch != "release" {
		t.Fatalf("creation replay reverted corrected selection: %+v", replay)
	}
	catalog, err := store.New(f.db).Project(ctx, "alice", f.root.ID)
	if err != nil || len(catalog.Repos) != 2 || catalog.Repos[0].Branch != "release" {
		t.Fatalf("stale catalog: %+v %v", catalog, err)
	}
	if err := projects.NewRepositoryReferences(f.db).CheckRepositoryRemoval(ctx, "extra", "alice"); err != nil {
		t.Fatalf("excluded repository still in use: %v", err)
	}
	loc, err := f.service.Resolve(ctx, "alice", f.root.ID, "")
	if err != nil || !loc.Ready || len(loc.Repos) != 2 || loc.Repos[0].Branch != "release" || loc.Repos[1].Position != 1 {
		t.Fatalf("stale bootstrap: %+v %v", loc, err)
	}
	if child := f.create(api.SpaceInput{Name: "work"}); !child.Ready || len(child.Repos) != 2 {
		t.Fatalf("child selected excluded member: %+v", child)
	}
}

func TestRootCheckoutCanDiscardLastFailedRepoOffline(t *testing.T) {
	f := newProjectFixture(t, projectDB(t))
	offline := projects.New(f.db, f.repositories, nil, nil)
	t.Cleanup(offline.Stop)
	router := httpHandler(offline)
	in := rootInput(reporef.RepoChoice{RepositoryID: "web", Branch: "typo"})
	request(t, router, "alice", "POST", "/projects", in, 200, &f.root)
	retry := f.spaces() + "/" + f.root.DefaultSpaceID + "/retry"
	if root := f.root.Spaces[0]; root.Ready || root.Repos[0].Error != "unavailable" {
		t.Fatalf("offline project: %+v", root)
	}
	var changed api.Space
	request(t, router, "alice", "POST", retry, `{"repos":[{"repositoryId":"web","branch":"main"}]}`, 200, &changed)
	if changed.Ready || changed.Repos[0].Branch != "main" {
		t.Fatalf("offline correction: %+v", changed)
	}
	var ready api.Space
	request(t, router, "alice", "POST", retry, `{"exclude":["web"]}`, 200, &ready)
	if !ready.Ready || ready.Repos == nil || len(ready.Repos) != 0 {
		t.Fatalf("expected empty project: %+v", ready)
	}
	if err := projects.NewRepositoryReferences(f.db).CheckRepositoryRemoval(t.Context(), "web", "alice"); err != nil {
		t.Fatal(err)
	}
}

type rootCheckoutHook struct {
	worktree.Client
	before func()
	lose   bool
}

func (c rootCheckoutHook) PrepareWorktree(ctx context.Context, in worktree.CheckoutInput) (worktree.CheckoutResult, error) {
	if c.before != nil {
		c.before()
	}
	result, err := c.Client.PrepareWorktree(ctx, in)
	if c.lose && result.Confirmed(in.Tree) {
		return worktree.CheckoutResult{}, io.ErrUnexpectedEOF
	}
	return result, err
}

func (c rootCheckoutHook) acquire(_ context.Context, _, _ string, _ []reporef.SessionRepo) (worktree.Client, func(), error) {
	return c, func() {}, nil
}

func TestProjectCreationProgressByOwnerAndRequest(t *testing.T) {
	t.Run("public", func(t *testing.T) { checkProjectCreationProgress(t, false) })
	t.Run("with credentials", func(t *testing.T) { checkProjectCreationProgress(t, true) })
}

func checkProjectCreationProgress(t *testing.T, withCredentials bool) {
	t.Helper()
	f := newProjectFixture(t, projectDB(t))
	if withCredentials {
		f.repositories["web"].CredentialID = "first"
		f.repositories["api"].CredentialID = "second"
	}
	in := rootInput(reporef.RepoChoice{RepositoryID: "web"}, reporef.RepoChoice{RepositoryID: "api", Branch: "typo"})
	path := "/projects?creationRequestId=" + in.RequestID
	type progress struct {
		ProjectID, ActiveRepositoryID string
		Ready, Failed                 []string
	}
	read := func(actor string) progress {
		t.Helper()
		var result struct {
			Projects []api.Project
			Creation *progress
		}
		request(t, f.router, actor, "GET", path, nil, 200, &result)
		if result.Projects == nil || len(result.Projects) != 0 || result.Creation == nil {
			t.Fatalf("expected only creation status, got %+v", result)
		}
		return *result.Creation
	}
	request(t, f.router, "alice", "GET", "/projects?creationRequestId=invalid", nil, 400, nil)
	request(t, f.router, "", "GET", path, nil, 401, nil)
	request(t, f.router, "alice", "POST", "/projects", rootInput(), 200, nil)
	if got := read("alice"); got.ProjectID != "" {
		t.Fatalf("matched another request with the same name: %+v", got)
	}
	calls := 0
	client := rootCheckoutHook{Client: &checkoutCatalog{Sandbox: f.sb}, before: func() {
		got := read("alice")
		if got.ProjectID == "" || len(got.Ready) != calls || len(got.Failed) != 0 || got.ActiveRepositoryID != in.Repos[calls].RepositoryID {
			t.Fatalf("checkout %d progress: %+v", calls, got)
		}
		calls++
	}}
	creator := projects.New(f.db, f.repositories, client.acquire, func(id string) (envauth.GitCredentialValue, bool) {
		return envauth.GitCredentialValue{EnvKey: "GITHUB_TOKEN", Host: "https://example.invalid", Secret: "fixture-" + id}, true
	})
	t.Cleanup(creator.Stop)
	request(t, httpHandler(creator), "alice", "POST", "/projects", in, 200, &f.root)
	got := read("alice")
	if calls != 2 || got.ProjectID != f.root.ID || got.ActiveRepositoryID != "" || len(got.Ready) != 1 || got.Ready[0] != "web" ||
		len(got.Failed) != 1 || got.Failed[0] != "api" {
		t.Fatalf("final progress: %+v", got)
	}
	if other := read("bob"); other.ProjectID != "" || len(other.Ready)+len(other.Failed) != 0 {
		t.Fatalf("another owner saw progress: %+v", other)
	}
}

func TestRootCheckoutReservationRejectsConcurrentCorrection(t *testing.T) {
	f := newProjectFixture(t, projectDB(t))
	in := rootInput(reporef.RepoChoice{RepositoryID: "web"})
	calls := 0
	client := rootCheckoutHook{Client: f.sb, before: func() {
		calls++
		request(t, f.router, "alice", "POST", "/projects", in, 200, &f.root)
		if f.root.Spaces[0].Ready {
			t.Fatal("creation replay reported ready before clone completed")
		}
		retry := f.spaces() + "/" + f.root.DefaultSpaceID + "/retry"
		request(t, f.router, "alice", "POST", retry, `{"repos":[{"repositoryId":"web","branch":"release"}]}`, 409, nil)
		request(t, f.router, "alice", "POST", retry, `{"exclude":["web"]}`, 409, nil)
	}}
	creator := projects.New(f.db, f.repositories, client.acquire, nil)
	t.Cleanup(creator.Stop)
	project, err := creator.CreateProject(t.Context(), "alice", in)
	if err != nil || calls != 1 || project.ID != f.root.ID || !project.Spaces[0].Ready || project.Spaces[0].Repos[0].Branch != "main" {
		t.Fatalf("invalid publication: %+v %v", project, err)
	}
}

func TestRootCheckoutRecoversLostReceipt(t *testing.T) {
	for _, empty := range []bool{false, true} {
		name := "with-commit"
		if empty {
			name = "unborn"
		}
		t.Run(name, func(t *testing.T) {
			f := newProjectFixture(t, projectDB(t))
			if empty {
				remote := t.TempDir()
				f.git(remote, "init", "--bare", "-b", "main")
				f.repositories["web"].RepoURL, f.repositories["web"].DefaultBranch = remote, ""
			}
			client := rootCheckoutHook{Client: f.sb, lose: true}
			creator := projects.New(f.db, f.repositories, client.acquire, nil)
			t.Cleanup(creator.Stop)
			in := rootInput(reporef.RepoChoice{RepositoryID: "web"})
			request(t, httpHandler(creator), "alice", "POST", "/projects", in, 200, &f.root)
			if f.root.Spaces[0].Ready {
				t.Fatal("lost reply marked ready")
			}
			dir := f.path("", "web")
			draft := filepath.Join(dir, "draft")
			write(t, draft, "local")
			retry := f.spaces() + "/" + f.root.DefaultSpaceID + "/retry"
			offline := projects.New(f.db, f.repositories, nil, nil)
			t.Cleanup(offline.Stop)
			request(t, httpHandler(offline), "alice", "POST", retry, "{}", 200, nil)
			request(t, f.router, "alice", "POST", retry, `{"exclude":["web"]}`, 409, nil)
			request(t, f.router, "alice", "POST", retry, `{"repos":[{"repositoryId":"web","branch":"release"}]}`, 409, nil)
			var ready api.Space
			request(t, f.router, "alice", "POST", retry, "{}", 200, &ready)
			if !ready.Ready || !ready.Repos[0].Ready || (ready.Repos[0].BaseSHA == "") != empty || read(t, draft) != "local" {
				t.Fatalf("lost base clone or edits: %+v", ready)
			}
			f.git(dir, "add", "draft")
			f.git(dir, "commit", "-m", "first local commit")
		})
	}
}

func TestRootRetryDistinguishesOmittedAndClearedBranch(t *testing.T) {
	f := newProjectFixture(t, projectDB(t))
	in := rootInput(reporef.RepoChoice{RepositoryID: "api", Branch: "typo"})
	request(t, f.router, "alice", "POST", "/projects", in, 200, &f.root)
	path := f.spaces() + "/" + f.root.DefaultSpaceID + "/retry"
	var unchanged api.Space
	request(t, f.router, "alice", "POST", path, `{"repos":[{"repositoryId":"api"}]}`, 200, &unchanged)
	if unchanged.Ready || unchanged.Repos[0].Branch != "typo" {
		t.Fatalf("omitted branch replaced the saved selection: %+v", unchanged)
	}
	var ready api.Space
	request(t, f.router, "alice", "POST", path, `{"repos":[{"repositoryId":"api","branch":""}]}`, 200, &ready)
	if !ready.Ready || ready.Repos[0].Branch != "main" || f.git(f.path("", "api"), "branch", "--show-current") != "main" {
		t.Fatalf("cleared branch did not select the remote default: %+v", ready)
	}
}

func TestRootCheckoutRejectsTagOrBrokenDefault(t *testing.T) {
	f := newProjectFixture(t, projectDB(t))
	remote := t.TempDir()
	f.git(remote, "clone", "--bare", "--", f.repositories["web"].RepoURL, ".")
	f.git(remote, "tag", "tag-only", "main")
	f.git(remote, "symbolic-ref", "HEAD", "refs/heads/missing")
	f.repositories["web"].RepoURL, f.repositories["web"].DefaultBranch = remote, ""
	in := rootInput(reporef.RepoChoice{RepositoryID: "web"})
	request(t, f.router, "alice", "POST", "/projects", in, 200, &f.root)
	if root := f.root.Spaces[0]; root.Ready || root.Repos[0].Error != "missingBase" {
		t.Fatalf("broken remote HEAD treated as empty repository: %+v", root)
	}
	retry := f.spaces() + "/" + f.root.DefaultSpaceID + "/retry"
	var tag api.Space
	request(t, f.router, "alice", "POST", retry, `{"repos":[{"repositoryId":"web","branch":"tag-only"}]}`, 200, &tag)
	if tag.Ready || tag.Repos[0].Error != "missingBase" {
		t.Fatalf("tag accepted as branch: %+v", tag)
	}
	var ready api.Space
	request(t, f.router, "alice", "POST", retry, `{"repos":[{"repositoryId":"web","branch":"main"}]}`, 200, &ready)
	if !ready.Ready || ready.Repos[0].Branch != "main" {
		t.Fatalf("explicit branch could not repair checkout: %+v", ready)
	}
}

func TestCheckoutReceiptWhileCloneIsStillPublishing(t *testing.T) {
	for _, space := range []string{"", uuid.NewString()} {
		name := "root"
		if space != "" {
			name = "linked"
		}
		t.Run(name, func(t *testing.T) {
			f := newProjectFixture(t, projectDB(t))
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			gate := t.TempDir()
			t.Setenv("CLONE_GATE", gate)
			interceptGit(t, `if [ "$5" = clone ]; then
    touch "$CLONE_GATE/started"
    while [ ! -f "$CLONE_GATE/release" ]; do sleep 0.01; done
fi`)
			in := worktree.CheckoutInput{Tree: worktree.Tree{RepoDir: "web", SpaceID: space, URL: f.repositories["web"].RepoURL}, AllowClone: true}
			if space != "" {
				in.Branch = "topic"
			}
			result := make(chan worktree.CheckoutResult, 1)
			go func() {
				out, _ := f.sb.PrepareWorktree(ctx, in)
				result <- out
			}()
			release := sync.OnceFunc(func() { write(t, filepath.Join(gate, "release"), "") })
			defer release()
			for {
				if _, err := os.Stat(filepath.Join(gate, "started")); err == nil {
					break
				}
				select {
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				case <-time.After(10 * time.Millisecond):
				}
			}
			// A disconnected caller can ask for a receipt before the remote
			// clone returns. Only a different repository may report absence.
			_, conflict := f.sb.CheckoutReceipt(ctx, in)
			other := in
			other.RepoDir = "api"
			absent, err := f.sb.CheckoutReceipt(ctx, other)
			release()
			if complete := <-result; !complete.Confirmed(in.Tree) || conflict == nil || err != nil || absent.Confirmed(other.Tree) {
				t.Fatalf("clone=%+v, overlap=%v, unrelated=%+v %v", complete, conflict, absent, err)
			}
			receipt, err := f.sb.CheckoutReceipt(ctx, in)
			if err != nil || !receipt.Confirmed(in.Tree) {
				t.Fatalf("receipt after publication: %+v %v", receipt, err)
			}
		})
	}
}
