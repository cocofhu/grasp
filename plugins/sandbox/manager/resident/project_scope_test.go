package resident

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	captureapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes/capture"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

type capturedChanges struct {
	changesapi.Capture
	dirs      []string
	checkouts []captureapi.Checkout
	refreshed []changesapi.Scope
}

func inspectCheckouts(t *testing.T, inspect func(captureapi.Checkout, captureapi.Guest)) func(context.Context, captureapi.VisitCheckouts) {
	t.Helper()
	return func(_ context.Context, visit captureapi.VisitCheckouts) {
		t.Helper()
		err := visit(func(checkout captureapi.Checkout) error {
			guest, err := checkout.Open()
			if err != nil {
				return err
			}
			inspect(checkout, guest)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestDisabledWorkspaceObserverSkipsResidentAccess(t *testing.T) {
	s := &Service{}
	s.beforeWorkspaceRelease(t.Context(), &sandboxrecord.Resident{Status: sandboxstate.SandboxStatusRunning}, nil)
	if open, err := s.WorkspaceForChanges(t.Context(), changesapi.Scope{}, ""); open != nil || !errors.Is(err, changesapi.ErrUnavailable) {
		t.Fatalf("disabled capture resolved a workspace: %v", err)
	}
}

func (c *capturedChanges) Refresh(_ context.Context, s changesapi.Scope) error {
	c.refreshed = append(c.refreshed, s)
	return nil
}

func TestFinalGitCapturePrecedesWorkspaceBackup(t *testing.T) {
	f := newStopFixture(t)
	live, restored, _ := f.installArchiveGuest(t)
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
	visits := 0
	f.sbx.SetWorkspaceChanges(captureapi.Resident{Archive: inspectCheckouts(t, func(captureapi.Checkout, captureapi.Guest) {
		visits++
		// Record a dirty tree without changing the live checkout.
		ref = strings.TrimSpace(git(repo, "-c", "user.name=Test", "-c", "user.email=test@example.com", "stash", "create"))
		if ref == "" {
			t.Fatal("missing dirty tree")
		}
	})})
	f.stop(t)
	f.resume(t)
	repo = filepath.Join(restored, "web")
	if visits != 1 || git(repo, "show", ref+":draft.txt") != "draft" ||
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
	f.sbx.SetWorkspaceChanges(captureapi.Resident{
		Bind: func(checkout captureapi.Guest) changesapi.Capture {
			got.dirs = append(got.dirs, checkout.WorkspacePath())
			return got
		},
		Archive: inspectCheckouts(t, func(checkout captureapi.Checkout, guest captureapi.Guest) {
			got.dirs = append(got.dirs, guest.WorkspacePath())
			got.checkouts = append(got.checkouts, checkout)
		}),
	})
	guest, err := f.sbx.Get(row.SandboxID)
	if err != nil {
		t.Fatal(err)
	}
	f.sbx.beforeWorkspaceRelease(ctx, guest, nil)
	if len(got.checkouts) != 2 {
		t.Fatalf("want one snapshot per checkout, got %v", got.checkouts)
	}
	for _, entry := range got.checkouts {
		if entry.SpaceID == "hidden" || len(entry.Repos) != 1 {
			t.Fatalf("snapshot leaked owner %+v", entry)
		}
	}
	scope := captureapi.SpaceScope("other-space", "child", row.Repos)
	open, err := f.sbx.WorkspaceForChanges(ctx, scope, scope.SpaceID)
	if err != nil || open == nil || len(got.dirs) != 2 {
		t.Fatalf("lookup unexpectedly failed or opened checkout: %v %v", err, got.dirs)
	}
	snapshot, err := open()
	if err != nil {
		t.Fatal(err)
	}
	if err := snapshot.Refresh(ctx, scope); err != nil {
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
