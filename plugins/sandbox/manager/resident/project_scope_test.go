package resident

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	captureapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes/capture"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

type capturedChanges struct {
	dirs      []string
	finished  []changesapi.Scope
	refreshed []changesapi.Scope
}

func (c *capturedChanges) Initialize(context.Context, changesapi.Scope) {}
func (c *capturedChanges) Finish(_ context.Context, s changesapi.Scope) {
	c.finished = append(c.finished, s)
}
func (c *capturedChanges) Refresh(_ context.Context, s changesapi.Scope) error {
	c.refreshed = append(c.refreshed, s)
	return nil
}

func TestFinalGitCapturePrecedesWorkspaceBackup(t *testing.T) {
	f := newStopFixture(t)
	live, restored, _ := installArchiveGuest(t)
	row := f.row(t)
	row.Repos = []reporef.SessionRepo{{RepositoryID: "web", Name: "web", RepoDirName: "web"}}
	if err := f.db.Save(&row).Error; err != nil {
		t.Fatal(err)
	}
	git := func(root string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return string(out)
	}
	git(live, "init", "-q", "web")
	repo := filepath.Join(live, "web")
	write := func(data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, "draft.txt"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("committed")
	git(repo, "add", "draft.txt")
	git(repo, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "initial")
	write("draft")
	var ref string
	capture := &capturedChanges{}
	f.sbx.SetWorkspaceChanges(func(worktree.Snapshots) changesapi.Capture {
		sb := &gateway.Sandbox{WorkspaceDir: live}
		trees, err := sb.CaptureWorkspaceTrees(t.Context(), []worktree.Query{{Directory: "web"}})
		if err != nil || len(trees) != 1 || trees[0].Ref == "" || trees[0].Ref == trees[0].Head {
			t.Fatalf("missing dirty tree: %v %v", trees, err)
		}
		ref = trees[0].Ref
		return capture
	})
	f.stop(t)
	f.resume(t)
	repo = filepath.Join(restored, "web")
	if len(capture.finished) != 1 || git(repo, "show", ref+":draft.txt") != "draft" ||
		git(repo, "status", "--porcelain") != " M draft.txt\n" {
		t.Fatal("backup did not preserve both the captured tree and the uncommitted edit")
	}
}

func TestProjectSnapshotsBelongToTheCheckout(t *testing.T) {
	f := newStopFixture(t)
	ctx := t.Context()
	row := f.row(t)
	row.Repos = []reporef.SessionRepo{{RepositoryID: "web", Name: "web", RepoDirName: "web"}}
	if err := f.db.Save(&row).Error; err != nil {
		t.Fatal(err)
	}
	for _, v := range []struct{ id, user, space, dir string }{
		{"peer", row.UserID, row.SpaceID, "."},
		{"child", row.UserID, "other-space", ".grasp-spaces/child"},
		{"foreign", "other-user", "hidden", ".grasp-spaces/hidden"},
	} {
		next := row
		next.ID, next.UserID, next.SpaceID, next.WorkDir, next.ChatID = v.id, v.user, v.space, v.dir, v.id
		if err := f.db.Create(&next).Error; err != nil {
			t.Fatal(err)
		}
	}
	got := &capturedChanges{}
	f.sbx.SetWorkspaceChanges(func(checkout worktree.Snapshots) changesapi.Capture {
		got.dirs = append(got.dirs, checkout.(*gateway.Sandbox).WorkspaceDir)
		return got
	})
	guest, err := f.sbx.Get(row.SandboxID)
	if err != nil {
		t.Fatal(err)
	}
	f.sbx.archiveWorkspaceChanges(ctx, guest, nil)
	if len(got.finished) != 2 {
		t.Fatalf("want one snapshot per checkout, got %v", got.finished)
	}
	for _, scope := range got.finished {
		if scope.SessionID != "" || scope.SpaceID == "hidden" || len(scope.Repos) != 1 {
			t.Fatalf("snapshot leaked owner %+v", scope)
		}
	}
	scope := captureapi.SpaceScope("other-space", "child", row.Repos)
	if err := f.sbx.RefreshWorkspaceChanges(ctx, scope, scope.SpaceID); err != nil {
		t.Fatal(err)
	}
	if len(got.refreshed) != 1 || got.dirs[len(got.dirs)-1] != "/root/workspace/.grasp-spaces/child" {
		t.Fatalf("wrong checkout %+v", got.dirs)
	}
	for _, bad := range []struct{ session, space, query string }{
		{"foreign", "hidden", "hidden"}, {"missing", "other-space", "other-space"}, {"child", "other-space", "default"}, {"child", "default", ""},
	} {
		if _, err := f.sbx.WorkspaceForChanges(ctx, captureapi.SpaceScope(bad.space, bad.session, nil), bad.query); !errors.Is(err, changesapi.ErrUnavailable) {
			t.Fatalf("redirected snapshot %v: %v", bad, err)
		}
	}
}

func TestPendingProjectCleanupCannotStartAnotherSave(t *testing.T) {
	f := newStopFixture(t)
	row := f.row(t)
	records := sandboxrecords.NewRecords(f.db)
	if ok, err := records.HasResident(row.SandboxID); err != nil || !ok {
		t.Fatalf("lost resident %v", err)
	}
	if pending, err := records.MarkCleanupPending(row.SandboxID); err != nil || !pending {
		t.Fatalf("cleanup failed %v", err)
	}
	owner, release, err := f.sbx.holdWorkspace(t.Context(), row.SandboxID, true)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err := records.BeginSave(row.SandboxID, owner, sandboxstate.SandboxRecoveryKindFiles); err == nil {
		t.Fatal("claimed a project pending cleanup")
	}
	if pending, err := records.MarkCleanupPending(row.SandboxID + 1); err != nil || pending {
		t.Fatalf("missing resident resurrected by cleanup %v", err)
	}
	if ok, err := records.HasResident(row.SandboxID + 1); err != nil || ok {
		t.Fatalf("unexpected resident %v", err)
	}
}

func TestProjectTurnFailurePreservesUsageAndDisconnectReason(t *testing.T) {
	disconnected := gateway.NewACPClient("127.0.0.1", 1)
	for _, result := range []*gateway.ChatResult{
		{Interrupted: true}, {Interrupted: true, ErrorText: "unexpected close"}, {Failed: true, StopReason: gateway.ACPStopRefusal}, {Failed: true}, {Failed: true, ErrorText: "model unavailable"},
	} {
		result.Usage = &tokens.TokenUsage{InputTokens: 5}
		usage, _, err := chatUsageResult(t.Context(), disconnected, result, nil)
		if err == nil || usage == nil || usage.InputTokens != 5 || usage == result.Usage {
			t.Fatalf("result=%+v usage=%+v err=%v", result, usage, err)
		}
		if result.Interrupted && !errors.Is(err, gateway.ErrConnClosed) {
			t.Fatalf("missing cause: %v", err)
		}
	}
}
