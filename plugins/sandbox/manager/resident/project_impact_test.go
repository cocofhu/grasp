package resident

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/projectstate"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

func TestInspectProjectRequiresVerifiedCheckout(t *testing.T) {
	f := newStopFixture(t)
	ctx := t.Context()
	inspect := func() projectstate.ResourceImpact {
		t.Helper()
		report, err := f.sbx.InspectProject(ctx, "alice", "project", projectstate.DeleteProject)
		if err != nil || !report.Allocated || !report.Running {
			t.Fatal(report, err)
		}
		return report
	}
	f.exec.setGuestBusy(true)
	if report := inspect(); !report.Busy {
		t.Fatal("active guest reported safe to delete", report)
	}
	f.exec.setGuestBusy(false)
	if report := inspect(); !report.Unverified {
		t.Fatal("accepted a guest without a verified checkout", report)
	}
	f.fg.Commands.Set(func(ctx context.Context, command string, input io.Reader) ([]byte, error) {
		if strings.Contains(command, "'python3' '-s'") && !strings.Contains(command, "--stamp") {
			data, err := io.ReadAll(input)
			if err != nil || string(data) != projectGitSafety {
				return nil, sandboxapi.ErrWorkspaceBusy
			}
			return []byte(verifiedCheckout + "\n"), nil
		}
		return f.exec.run(ctx, command, input)
	})
	if report := inspect(); report.Unverified || !strings.HasSuffix(report.Stamp, strings.Repeat("a", 64)) {
		t.Fatal("missing verified checkout stamp", report)
	}
	if report, err := f.sbx.InspectProject(ctx, "alice", "project", projectstate.RestoreProject); err != nil || !report.Unverified {
		t.Fatal("restore accepted a running guest", report, err)
	}
}

func TestApplyProjectArchiveRestoreAndDelete(t *testing.T) {
	f := newStopFixture(t)
	ctx := t.Context()
	store := sandboxrecords.NewServices(f.db)
	for _, id := range []string{"project", "other"} {
		row := sandboxrecords.ServiceRecord{ProjectService: sandboxapi.ProjectService{ID: id, Name: "web", SpaceID: "root", Command: "serve"}}
		if err := store.Save(ctx, "alice", id, &row, false); err != nil {
			t.Fatal(err)
		}
	}
	apply := func(action projectstate.LifecycleAction) {
		t.Helper()
		if err := f.sbx.ApplyProject(ctx, "alice", "project", action); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}
	inspect := func(id string) projectstate.ResourceImpact {
		t.Helper()
		report, err := f.sbx.InspectProject(ctx, "alice", id, projectstate.ArchiveProject)
		if err != nil {
			t.Fatal(err)
		}
		return report
	}
	if before := inspect("project"); !before.Allocated || !before.Running || before.Unverified || before.Services != 1 {
		t.Fatal(before)
	}
	apply(projectstate.ArchiveProject)
	archived := inspect("project")
	if !archived.Allocated || archived.Running || archived.Unverified || archived.Points == 0 || archived.Services != 1 {
		t.Fatal("archive lost project data", archived)
	}
	apply(projectstate.RestoreProject)
	if got := inspect("project"); got.Stamp != archived.Stamp || got.Unverified {
		t.Fatal("restore should verify the saved copy without starting a new guest", got)
	}
	apply(projectstate.DeleteProject)
	apply(projectstate.DeleteProject)
	if got := inspect("project"); got.Allocated || got.Services != 0 || got.Points != 0 {
		t.Fatal("incomplete deletion", got)
	}
	if got := inspect("other"); got.Allocated || got.Services != 1 {
		t.Fatal("deletion affected an unrelated service", got)
	}
}

func TestApplyProjectKeepsUnverifiedGuest(t *testing.T) {
	f := newStopFixture(t)
	ctx := t.Context()
	row := f.recovery(t)
	row.Status = sandboxstate.SandboxStatusStopped
	row.RecoveryKind = sandboxstate.SandboxRecoveryKindSnapshot
	if err := f.db.Save(row).Error; err != nil {
		t.Fatal(err)
	}
	report, err := f.sbx.InspectProject(ctx, "alice", row.ProjectID, projectstate.DeleteProject)
	if err != nil || report.Running || !report.Unverified || report.Points != 1 {
		t.Fatal("snapshot does not match the live guest", report, err)
	}
	if err := f.sbx.ApplyProject(ctx, "alice", row.ProjectID, projectstate.DeleteProject); err == nil || !f.fg.Has(row.Name) {
		t.Fatal("deleted unverified snapshot", err)
	}
	row.CleanupPending = true
	if err := f.sbx.verifySavedProject(ctx, (*sandboxrecord.Resident)(row)); err == nil {
		t.Fatal("cleanup is still pending")
	}
}
