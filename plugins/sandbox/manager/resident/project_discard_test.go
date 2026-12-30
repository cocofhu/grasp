package resident

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/projectstate"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

func TestDiscardProjectAfterFailedSnapshotResume(t *testing.T) {
	ctx := t.Context()
	f := newStopFixture(t)
	f.fg.Driver = gateway.DriverE2B
	row := f.recovery(t)
	row.Status = sandboxstate.SandboxStatusError
	row.RecoveryKind = sandboxstate.SandboxRecoveryKindSnapshot
	if err := f.db.Save(row).Error; err != nil {
		t.Fatal(err)
	}
	// The provider resumed the VM, but its checkout failed validation.
	f.fg.FailStart, f.fg.FailStop = true, true
	f.fg.Commands.Set(func(context.Context, string, io.Reader) ([]byte, error) {
		t.Error("discard attempted to inspect or archive files")
		return nil, errors.New("unavailable")
	})
	service := sandboxrecords.ServiceRecord{ProjectService: sandboxapi.ProjectService{ID: "svc", Name: "web", SpaceID: "root", Command: "serve"}}
	if err := sandboxrecords.NewServices(f.db).Save(ctx, row.ProjectOwner, row.ProjectID, &service, false); err != nil {
		t.Fatal(err)
	}
	inspect := func() projectstate.ResourceImpact {
		t.Helper()
		impact, err := f.sbx.InspectProject(ctx, row.ProjectOwner, row.ProjectID, projectstate.DeleteProject)
		if err != nil || !impact.CanDiscard || !impact.Unverified || impact.Running {
			t.Fatal("failed snapshot was not eligible for discard", impact, err)
		}
		return impact
	}
	discard := func() error {
		return f.sbx.ApplyProject(ctx, row.ProjectOwner, row.ProjectID, projectstate.DiscardProject)
	}
	before := inspect()
	if before.Busy || before.Services != 1 || before.Points != 1 {
		t.Fatal(before)
	}
	f.exec.setGuestBusy(true)
	if impact := inspect(); !impact.Busy || !impact.ChatsOnly || discard() == nil {
		t.Fatal("discard ignored an active chat", impact)
	}
	f.exec.setGuestBusy(false)
	if inspect() != before {
		t.Fatal("the impact changed after the chat stopped")
	}
	f.fg.FailDelete = true
	if discard() == nil || !f.recovery(t).CleanupPending || !f.fg.Has(row.Name) {
		t.Fatal("lost the interrupted cleanup")
	}
	f.fg.FailDelete = false
	inspect()
	if err := discard(); err != nil {
		t.Fatal(err)
	}
	after, err := f.sbx.InspectProject(ctx, row.ProjectOwner, row.ProjectID, projectstate.DeleteProject)
	if err != nil || after.Allocated || after.CanDiscard || after.Services != 0 || f.fg.Has(row.Name) {
		t.Fatal("discard left resources behind", after, err)
	}
}

func TestDiscardProjectRequiresAnInactiveIdentifiedGuest(t *testing.T) {
	ctx := t.Context()
	f := newStopFixture(t)
	row := f.recovery(t)
	discard := func() error {
		return f.sbx.ApplyProject(ctx, row.ProjectOwner, row.ProjectID, projectstate.DiscardProject)
	}
	blocked := func() {
		t.Helper()
		report, err := f.sbx.InspectProject(ctx, row.ProjectOwner, row.ProjectID, projectstate.DeleteProject)
		if err != nil || report.CanDiscard || discard() == nil || !f.fg.Has(row.Name) || f.recovery(t).CleanupPending {
			t.Fatal("unsafe discard", report, err)
		}
	}
	for _, status := range []sandboxstate.SandboxStatus{sandboxstate.SandboxStatusCreating, sandboxstate.SandboxStatusResuming, sandboxstate.SandboxStatusRunning} {
		if err := f.db.Model(row).Update("status", status).Error; err != nil {
			t.Fatal(err)
		}
		blocked()
	}
	records := sandboxrecords.NewRecords(f.db)
	if err := records.AcquireExternal(ctx, row.ID, "terminal", workspaceLease); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(row).Update("status", sandboxstate.SandboxStatusStopped).Error; err != nil {
		t.Fatal(err)
	}
	blocked()
	if err := records.ReleaseWorkspace(ctx, row.ID, "terminal"); err != nil {
		t.Fatal(err)
	}
	for _, activity := range []gateway.GuestActivity{{Interaction: true}, {Background: true}} {
		f.fg.Activity = func() (gateway.GuestActivity, error) { return activity, nil }
		blocked()
	}
	f.fg.Activity = func() (gateway.GuestActivity, error) { return gateway.GuestActivity{}, errors.New("no reply") }
	blocked()
	f.fg.Activity = nil
	f.fg.FailStatus = true
	blocked()
	f.fg.FailStatus = false
	f.fg.SetStatus(row.Name, "pending")
	blocked()
	f.fg.SetStatus(row.Name, "stopped")
	if err := records.AcquireWorkspace(ctx, row.ID, "writer", true, workspaceLease); err != nil {
		t.Fatal(err)
	}
	blocked()
	if err := records.ReleaseWorkspace(ctx, row.ID, "writer"); err != nil {
		t.Fatal(err)
	}
	if err := records.AcquireWorkspace(ctx, row.ID, "expired", true, -workspaceLease); err != nil {
		t.Fatal(err)
	}
	f.fg.FailStart = true
	report, err := f.sbx.InspectProject(ctx, row.ProjectOwner, row.ProjectID, projectstate.DeleteProject)
	if err != nil || !report.CanDiscard || report.Busy || !report.Unverified {
		t.Fatal("stopped guest without a recovery point", report, err)
	}
	if err := discard(); err != nil || f.fg.Has(row.Name) || f.exec.archives != 0 {
		t.Fatal("could not remove a stopped guest directly", err)
	}
}
