package projects_test

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
)

func TestRebasedWorktreeSurvivesGarbageCollectedStartPoint(t *testing.T) {
	f := newFixture(t, "web")
	f.service.SetWorkspaceSessions(new(sessionRemoval))
	root := f.path("", "web")
	f.git(root, "switch", "-c", "temporary")
	f.git(root, "commit", "--allow-empty", "-m", "temporary base")
	start := f.git(root, "rev-parse", "HEAD")
	f.git(root, "switch", "main")
	child := f.create(api.SpaceInput{Name: "Feature", Branch: "topic", Repos: []api.Pick{{RepositoryID: "web", BaseRef: "temporary"}}})
	if !child.Ready || len(child.Repos) != 1 || child.Repos[0].BaseSHA != start {
		t.Fatalf("unexpected checkout: %+v", child)
	}
	requested := worktree.CheckoutInput{
		Tree: worktree.Tree{
			SpaceID: child.ID, RepoDir: "web", URL: f.repositories["web"].RepoURL,
			Branch: child.Repos[0].Branch,
		},
		BaseRef: "temporary",
	}
	if result, err := f.sb.CheckoutReceipt(t.Context(), requested); err != nil || result.BaseSHA != start {
		t.Fatalf("recover initial checkout receipt: %+v %v", result, err)
	}
	tree := f.path(child.ID, "web")
	f.commit(child.ID, "web", "200")
	f.git(tree, "rebase", "--onto", "main", "temporary")
	want := f.git(tree, "rev-parse", "HEAD")
	f.git(root, "branch", "-D", "temporary")
	f.git(root, "reflog", "expire", "--expire=now", "--all")
	f.git(root, "gc", "--prune=now")
	if strings.Contains(f.git(root, "cat-file", "--batch-check=%(objectname)", "--batch-all-objects"), start) {
		t.Fatal("test requires a pruned commit")
	}
	f.git(tree, "fsck")
	if _, err := f.sb.CheckoutReceipt(t.Context(), requested); err == nil {
		t.Fatal("missing start object accepted for an unconfirmed checkout")
	}
	mismatch := requested.Tree
	mismatch.BaseSHA = want
	preflight := f.sb.WorktreePreflight()
	if err := preflight.ValidateWorktrees(t.Context(), []worktree.Tree{mismatch}); err == nil {
		t.Fatal("accepted a different recorded start point")
	}
	if err := f.service.Validate(t.Context(), "alice", f.root.ID, preflight); err != nil {
		t.Errorf("release preflight: %v", err)
	}
	coldRestoreProject(t, f)
	if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb); err != nil {
		t.Errorf("restore: %v", err)
	}
	if got := f.git(f.path(child.ID, "web"), "rev-parse", "HEAD"); got != want {
		t.Fatalf("restore changed HEAD: %s", got)
	}
	request(t, f.router, "alice", "POST", f.spaces()+"/"+child.ID+"/delete", "{}", 200, nil)
	if got := f.git(root, "rev-parse", child.Repos[0].Branch); got != want {
		t.Fatalf("rebased commit lost on removal: %s", got)
	}
}
