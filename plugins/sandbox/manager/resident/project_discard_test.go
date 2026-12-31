package resident

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/projectstate"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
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
		if err != nil || !impact.Unverified || impact.Running {
			t.Fatal("missing snapshot warning", impact, err)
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
	if impact := inspect(); !impact.Busy {
		t.Fatal("preview missed an active chat", impact)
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
	if err != nil || after.Allocated || after.Services != 0 || f.fg.Has(row.Name) {
		t.Fatal("discard left resources behind", after, err)
	}
}

func TestDeleteProjectRevokesWorkspaceReadersOnlyForItsOwnGuest(t *testing.T) {
	ctx := t.Context()
	f := newStopFixture(t)
	row := f.recovery(t)
	records := sandboxrecords.NewRecords(f.db)
	_, release, err := f.sbx.AcquireProject(ctx, row.ProjectOwner, row.ProjectID, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err := records.AcquireExternal(ctx, row.ID, "terminal", workspaceLease); err != nil {
		t.Fatal(err)
	}
	if err := records.AcquireWorkspace(ctx, row.ID, "setup", false, workspaceLease); err != nil {
		t.Fatal(err)
	}
	wrong := sandboxrecord.Resident(*row)
	wrong.ProjectOwner = "other"
	if err := records.AcquireProjectRemoval(ctx, &wrong, "delete", workspaceLease); err == nil {
		t.Fatal("borrowed another owner's allocation")
	}
	wrong = sandboxrecord.Resident(*row)
	wrong.Name += "-old"
	if err := records.AcquireProjectRemoval(ctx, &wrong, "delete", workspaceLease); err == nil {
		t.Fatal("borrowed a replacement guest")
	}
	if err := f.sbx.Destroy(ctx, row.ID); err == nil || !f.fg.Has(row.Name) {
		t.Fatal("ordinary sandbox removal bypassed workspace readers")
	}
	if err := records.CheckWorkspace(ctx, row.ID, "setup"); err != nil {
		t.Fatal("lost the original reader", err)
	}
	f.fg.Activity = func() (gateway.GuestActivity, error) {
		return gateway.GuestActivity{Model: true, Interaction: true, Background: true}, nil
	}
	report, err := f.sbx.InspectProject(ctx, row.ProjectOwner, row.ProjectID, projectstate.DeleteProject)
	if err != nil || !report.Busy {
		t.Fatal("missing activity warning", report, err)
	}
	f.fg.FailDelete = true
	apply := func() error {
		return f.sbx.ApplyProject(ctx, row.ProjectOwner, row.ProjectID, projectstate.DeleteProject)
	}
	if err := apply(); err == nil || !f.recovery(t).CleanupPending {
		t.Fatal("cleanup was not attempted or recorded", err)
	}
	for _, id := range []string{"terminal", "setup"} {
		if err := records.RenewWorkspace(ctx, row.ID, id, workspaceLease); err == nil {
			t.Fatal("reader survived deletion", id)
		}
	}
	f.fg.FailDelete = false
	if err := apply(); err != nil || f.fg.Has(row.Name) || f.exec.archives != 0 {
		t.Fatal("active sandbox prevented deletion", err)
	}
}

func TestDeleteProjectWaitsForExclusiveWriter(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	f := newStopFixture(t)
	row := f.recovery(t)
	records := sandboxrecords.NewRecords(f.db)
	if err := records.AcquireWorkspace(ctx, row.ID, "save", true, workspaceLease); err != nil {
		t.Fatal(err)
	}
	if err := records.AcquireProjectRemoval(ctx, (*sandboxrecord.Resident)(row), "delete", workspaceLease); !errors.Is(err, sandboxapi.ErrWorkspaceBusy) {
		t.Fatal("stole an active writer", err)
	}
	done := make(chan error, 1)
	go func() {
		done <- f.sbx.ApplyProject(ctx, row.ProjectOwner, row.ProjectID, projectstate.DeleteProject)
	}()
	select {
	case err := <-done:
		t.Fatal("did not wait for the writer", err)
	case <-time.After(75 * time.Millisecond):
	}
	if err := records.ReleaseWorkspace(ctx, row.ID, "save"); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil || f.fg.Has(row.Name) {
		t.Fatal("did not continue after writer release", err)
	}
}
