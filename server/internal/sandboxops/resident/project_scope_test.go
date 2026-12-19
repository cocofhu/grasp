package resident

import (
	"context"
	"errors"
	"testing"

	conversation "github.com/cocofhu/grasp/internal/conversation/api/storage"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/repositories/api/reporef"
	sandboxmodule "github.com/cocofhu/grasp/internal/sandbox"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox/api/storage"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	changesapi "github.com/cocofhu/grasp/internal/workspacechanges/api"
	changes "github.com/cocofhu/grasp/internal/workspacechanges/api/capture"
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
	f.sbx.SetWorkspaceChanges(func(sb *sandbox.Sandbox) changesapi.Capture { got.dirs = append(got.dirs, sb.WorkspaceDir); return got })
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
	scope := changes.SpaceScope("other-space", "child", row.Repos)
	if err := f.sbx.RefreshWorkspaceChanges(ctx, scope, scope.SpaceID); err != nil {
		t.Fatal(err)
	}
	if len(got.refreshed) != 1 || got.dirs[len(got.dirs)-1] != "/root/workspace/.grasp-spaces/child" {
		t.Fatalf("wrong checkout %+v", got.dirs)
	}
	for _, bad := range []struct{ session, space, query string }{
		{"foreign", "hidden", "hidden"}, {"missing", "other-space", "other-space"}, {"child", "other-space", "default"}, {"child", "default", ""},
	} {
		if _, err := f.sbx.WorkspaceForChanges(ctx, changes.SpaceScope(bad.space, bad.session, nil), bad.query); !errors.Is(err, changesapi.ErrUnavailable) {
			t.Fatalf("redirected snapshot %v: %v", bad, err)
		}
	}
}

func TestPendingProjectCleanupCannotStartAnotherSave(t *testing.T) {
	f := newStopFixture(t)
	row := f.row(t)
	records := sandboxrecords.NewRecords(f.db)
	module := sandboxmodule.New(f.db, conversation.NewRecords(f.db))
	module.Start()
	defer module.Stop()
	if ok, err := records.HasResident(row.SandboxID); err != nil || !ok {
		t.Fatalf("lost resident %v", err)
	}
	if pending, err := records.MarkCleanupPending(row.SandboxID); err != nil || !pending {
		t.Fatalf("cleanup failed %v", err)
	}
	if err := records.BeginSave(row.SandboxID, models.SandboxRecoveryKindFiles); err == nil {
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
	disconnected := sandbox.NewACPClient("127.0.0.1", 1)
	for _, result := range []*sandbox.ChatResult{
		{Interrupted: true}, {Interrupted: true, ErrorText: "unexpected close"}, {Failed: true, StopReason: sandbox.ACPStopRefusal}, {Failed: true}, {Failed: true, ErrorText: "model unavailable"},
	} {
		result.Usage = &models.TokenUsage{InputTokens: 5}
		usage, _, err := chatUsageResult(t.Context(), disconnected, result, nil)
		if err == nil || usage == nil || usage.InputTokens != 5 || usage == result.Usage {
			t.Fatalf("result=%+v usage=%+v err=%v", result, usage, err)
		}
		if result.Interrupted && !errors.Is(err, sandbox.ErrConnClosed) {
			t.Fatalf("missing cause: %v", err)
		}
	}
}
