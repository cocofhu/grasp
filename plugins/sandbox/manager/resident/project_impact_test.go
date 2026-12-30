package resident

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/projectstate"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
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
	if report := inspect(); !report.Busy || report.ChatsOnly || !report.Unverified {
		t.Fatal("active guest reported safe to delete", report)
	}
	f.exec.setGuestBusy(false)
	if report := inspect(); !report.Unverified {
		t.Fatal("accepted a guest without a verified checkout", report)
	}
	f.verifyProjectCheckout()
	if report := inspect(); report.Unverified || report.ChatsOnly || !strings.HasSuffix(report.Stamp, strings.Repeat("a", 64)) {
		t.Fatal("missing verified checkout stamp", report)
	}
	if report, err := f.sbx.InspectProject(ctx, "alice", "project", projectstate.RestoreProject); err != nil || !report.Unverified {
		t.Fatal("restore accepted a running guest", report, err)
	}
}

func (f *stopFixture) verifyProjectCheckout() {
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
}

func TestInspectProjectDistinguishesChatActivity(t *testing.T) {
	f := newStopFixture(t)
	f.verifyProjectCheckout()
	ctx := t.Context()
	row := f.recovery(t)
	inspect := func(action projectstate.LifecycleAction, chatsOnly bool) projectstate.ResourceImpact {
		t.Helper()
		report, err := f.sbx.InspectProject(ctx, row.ProjectOwner, row.ProjectID, action)
		if err != nil || !report.Busy || report.ChatsOnly != chatsOnly || report.Unverified {
			t.Fatal(action, report, err)
		}
		return report
	}
	f.exec.setGuestBusy(true)
	running := inspect(projectstate.DeleteProject, true)
	inspect(projectstate.ArchiveProject, false)
	if err := f.sbx.ApplyProject(ctx, row.ProjectOwner, row.ProjectID, projectstate.DeleteProject); err == nil {
		t.Fatal("deleted a project while its worker was active")
	}
	f.exec.setGuestBusy(false)
	f.sbx.SetConversationBusyLookup(func(id uint) bool { return id == row.ID })
	if queued := inspect(projectstate.DeleteProject, true); queued != running {
		t.Fatal("inconsistent impact for queued and running chats", queued, running)
	}
	f.sbx.SetConversationBusyLookup(nil)
	idle, err := f.sbx.InspectProject(ctx, row.ProjectOwner, row.ProjectID, projectstate.DeleteProject)
	running.Busy, running.ChatsOnly = false, false
	if err != nil || idle != running || !strings.HasSuffix(idle.Stamp, strings.Repeat("a", 64)) {
		t.Fatal("closing chats changed the verified checkout", idle, running, err)
	}
}

func TestInspectProjectPreservesOtherBlockersAlongsideChats(t *testing.T) {
	f := newStopFixture(t)
	f.verifyProjectCheckout()
	ctx := t.Context()
	row := f.recovery(t)
	f.sbx.SetConversationBusyLookup(func(uint) bool { return true })
	blocked := func() {
		t.Helper()
		report, err := f.sbx.InspectProject(ctx, row.ProjectOwner, row.ProjectID, projectstate.DeleteProject)
		if err != nil || !report.Busy || report.ChatsOnly {
			t.Fatal("classified another blocker as chat activity", report, err)
		}
	}
	for _, activity := range []gateway.GuestActivity{{Model: true, Interaction: true}, {Model: true, Background: true}} {
		f.fg.Activity = func() (gateway.GuestActivity, error) { return activity, nil }
		blocked()
	}
	f.fg.Activity = func() (gateway.GuestActivity, error) { return gateway.GuestActivity{}, errors.New("offline") }
	blocked()
	f.fg.Activity = nil
	_, release, err := f.sbx.AcquireProject(ctx, row.ProjectOwner, row.ProjectID, nil)
	if err != nil {
		t.Fatal(err)
	}
	blocked()
	release()
	records := sandboxrecords.NewRecords(f.db)
	if err := records.AcquireExternal(ctx, row.ID, "terminal", workspaceLease); err != nil {
		t.Fatal(err)
	}
	blocked()
	if err := records.ReleaseWorkspace(ctx, row.ID, "terminal"); err != nil {
		t.Fatal(err)
	}
	if err := records.AcquireWorkspace(ctx, row.ID, "writer", true, workspaceLease); err != nil {
		t.Fatal(err)
	}
	blocked()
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

func TestProjectArchiveAndIdleRequireNoInteractiveUse(t *testing.T) {
	for _, driver := range []gateway.Driver{gateway.DriverDocker, gateway.DriverE2B} {
		for _, kind := range []string{"terminal", "desktop"} {
			t.Run(string(driver)+"/"+kind, func(t *testing.T) {
				checkProjectInteractiveUse(t, driver, kind)
			})
		}
	}
}

func checkProjectInteractiveUse(t *testing.T, driver gateway.Driver, kind string) {
	ctx := t.Context()
	f := newStopFixture(t)
	f.fg.Driver = driver
	peer := newSandboxService(t, f.db, &dockerState{})
	peer.mgr = f.sbx.mgr
	peer.SetBackupStore(f.store)
	row := f.recovery(t)
	expireModelIdle(t, peer, row.ID)
	inspect := func() bool {
		t.Helper()
		report, err := peer.InspectProject(ctx, row.ProjectOwner, row.ProjectID, projectstate.ArchiveProject)
		if err != nil {
			t.Fatal(err)
		}
		return report.Busy
	}
	if inspect() {
		t.Fatal("passive viewing should not block archive")
	}
	var release func()
	if kind == "terminal" {
		f.attachEchoSSHD(t)
		_, closeTerminal, err := f.sbx.AcquireTerminal(ctx, row.ID, row.ProjectOwner, "", row.Name)
		if err != nil {
			t.Fatal(err)
		}
		release = closeTerminal
	} else {
		var held atomic.Bool
		held.Store(true)
		f.fg.Activity = func() (gateway.GuestActivity, error) {
			return gateway.GuestActivity{Interaction: held.Load()}, nil
		}
		release = func() { held.Store(false) }
	}
	defer release()
	if !inspect() {
		t.Fatal("impact report omitted the activity blocker")
	}
	peer.idleSweep.Sweep(ctx)
	if err := peer.ApplyProject(ctx, row.ProjectOwner, row.ProjectID, projectstate.ArchiveProject); err == nil {
		t.Fatal("archive ignored interactive use after the first impact check")
	}
	if current := f.recovery(t); current.Status != sandboxstate.SandboxStatusRunning || current.RecoveryPhase != "" || f.exec.archives != 0 {
		t.Fatal("interactive guest was suspended or copied")
	}
	release()
	if inspect() {
		t.Fatal("disconnected user still blocks archive")
	}
	if err := peer.ApplyProject(ctx, row.ProjectOwner, row.ProjectID, projectstate.ArchiveProject); err != nil {
		t.Fatal(err)
	}
}

func TestDesktopTakeoverRefusedWhilePeerReleasesProject(t *testing.T) {
	ctx := t.Context()
	f := newStopFixture(t)
	row := f.recovery(t)
	peer := newSandboxService(t, f.db, &dockerState{})
	_, _, release, err := peer.holdWriter(ctx, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := f.sbx.SetDesktopControl(ctx, row.ID, "user", "viewer"); !errors.Is(err, sandboxapi.ErrWorkspaceBusy) {
		t.Fatalf("expected a conflict before forwarding input to the guest, got %v", err)
	}
}
