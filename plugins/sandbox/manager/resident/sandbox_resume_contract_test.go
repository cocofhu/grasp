package resident

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// Use the same observation as preview requests when asserting the returned guest and warm flag.
func (f *stopFixture) observedByName(t *testing.T, name string) *sandboxrecord.Resident {
	t.Helper()
	row, err := sandboxrecords.NewRecords(f.db).ByName(name)
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func TestEnsureRunningByNameSharesStoppedProject(t *testing.T) {
	f := newStopFixture(t)
	f.stop(t)
	row := f.recovery(t)
	var starts atomic.Int32
	f.fg.OnStart = func(gateway.GWStartOptions) { starts.Add(1) }
	if err := f.sbx.EnsureRunningByName(t.Context(), row.Name+"-missing"); err == nil || starts.Load() != 0 {
		t.Fatalf("unknown name started a guest: starts=%d err=%v", starts.Load(), err)
	}
	var group sync.WaitGroup
	for range 6 {
		group.Go(func() {
			if err := f.sbx.EnsureRunningByName(t.Context(), row.Name); err != nil {
				t.Errorf("preview reconnect: %v", err)
			}
		})
	}
	group.Wait()
	got := f.recovery(t)
	if got.Status != sandboxstate.SandboxStatusRunning || got.Name != row.Name || got.ID != row.ID || starts.Load() != 1 || len(f.exec.restoredArchives()) != 1 {
		t.Fatalf("reconnect did not share the restored guest: name=%q id=%d state=%s starts=%d restores=%d", got.Name, got.ID, got.Status, starts.Load(), len(f.exec.restoredArchives()))
	}
}

func TestEnsureRunningByNameRejectsReboundProject(t *testing.T) {
	f := newStopFixture(t)
	f.stop(t)
	row := f.recovery(t)
	observed := f.observedByName(t, row.Name)
	// Keep the timestamp unchanged to isolate the binding check under the lock.
	if err := f.db.Model(row).UpdateColumn("project_id", "replacement").Error; err != nil {
		t.Fatal(err)
	}
	if err := f.sbx.resumeForAccess(t.Context(), observed); !errors.Is(err, sandboxapi.ErrWorkspaceBusy) || f.recovery(t).Status != sandboxstate.SandboxStatusStopped {
		t.Fatalf("queued preview used a different project binding: %v", err)
	}
}

// Leave a real reservation in place after the previous writer has gone.
func (f *stopFixture) interruptRecovery(t *testing.T, id uint) {
	t.Helper()
	owner, unpin, err := f.sbx.holdWorkspace(t.Context(), id, true)
	if err != nil {
		t.Fatal(err)
	}
	defer unpin()
	release, err := f.sbx.reserveSandbox(id, owner)
	if err != nil {
		t.Fatal(err)
	}
	release(true)
}

func TestInterruptedFileResumePreservesStoppedGuest(t *testing.T) {
	t.Run("cold", func(t *testing.T) {
		checkInterruptedFileResume(t, sandboxstate.SandboxObservationStopped, false)
	})
	t.Run("retained with missing archive", func(t *testing.T) {
		checkInterruptedFileResume(t, sandboxstate.SandboxObservationExited, true)
	})
}

func checkInterruptedFileResume(t *testing.T, status sandboxstate.SandboxObservationStatus, retained bool) {
	t.Helper()
	ctx := t.Context()
	f := newStopFixture(t)
	f.stop(t)
	row := f.recovery(t)
	key := row.RecoveryPoints[0].Key
	f.interruptRecovery(t, row.ID)
	f.fg.SetStatus(row.Name, string(status))
	f.fg.OnStop = func() { t.Error("resume reconciliation attempted to release the retained guest") }
	f.fg.OnConfirmStop = f.fg.OnStop
	var starts atomic.Int32
	f.fg.OnStart = func(gateway.GWStartOptions) { starts.Add(1) }

	if retained {
		f.fg.NoFileStop = true
		if err := f.store.Delete(ctx, key); err != nil {
			t.Fatal(err)
		}
	}
	f.sbx.RetryRecoveryCleanup(ctx)
	if c, err := f.sbx.Capacity(); err != nil || c.Used != 0 || f.recovery(t).Status != sandboxstate.SandboxStatusStopped {
		t.Fatal("inactive guest kept a resume reservation")
	}
	if retained {
		if err := f.sbx.Wake(ctx, row.ID); err == nil || starts.Load() != 0 {
			t.Fatal("started a guest without a verified archive")
		}
		if _, err := f.store.Put(ctx, key, strings.NewReader(f.exec.archive)); err != nil {
			t.Fatal(err)
		}
		f.expectInstalledWorkspace(t)
	}
	if err := f.sbx.Wake(ctx, row.ID); err != nil {
		t.Fatal(err)
	}
	fresh := f.recovery(t)
	if fresh.Status != sandboxstate.SandboxStatusRunning || fresh.Name != row.Name || starts.Load() != 1 ||
		len(fresh.RecoveryPoints) != 1 || fresh.RecoveryPoints[0].Key != key {
		t.Fatal("retry did not preserve the guest and its recovery point")
	}
	if !retained && len(f.exec.restoredArchives()) != 1 {
		t.Fatal("cold retry did not restore the archived workspace")
	}
}

func (f *stopFixture) expectInstalledWorkspace(t *testing.T) {
	t.Helper()
	// The prior resume published its receipt before the process exited.
	// The retained workspace can now have edits newer than the archive.
	var checked atomic.Bool
	t.Cleanup(func() {
		if !checked.Load() {
			t.Error("retry skipped the restore receipt")
		}
	})
	t.Cleanup(f.fg.Commands.Set(func(_ context.Context, command string, _ io.Reader) ([]byte, error) {
		if strings.Contains(command, "'prepare'") {
			checked.Store(true)
			return []byte("installed"), nil
		}
		if strings.Contains(command, "-xzf") {
			t.Error("replaced an already restored workspace")
		}
		return nil, nil
	}))
}

func TestSandboxResumeKeepsInterruptedSaveOnTheOriginalGuest(t *testing.T) {
	f := newStopFixture(t)
	f.stop(t)
	row := f.recovery(t)
	f.fg.SetStatus(row.Name, string(sandboxstate.SandboxObservationRunning))
	if err := f.db.Model(row).Updates(map[string]any{
		"status": sandboxstate.SandboxStatusSaving, "recovery_phase": sandboxstate.SandboxRecoveryPhaseArchiving,
		"error": "interrupted archive",
	}).Error; err != nil {
		t.Fatal(err)
	}
	guest, warm, err := f.sbx.ensureObserved(t.Context(), f.observedByName(t, row.Name))
	if err != nil || !warm || guest == nil || guest.Password != row.Token {
		t.Fatalf("original guest not restored: attached=%t warm=%t err=%v", guest != nil, warm, err)
	}
	saved := f.recovery(t)
	if saved.Status != sandboxstate.SandboxStatusRunning || saved.Error != "" || saved.RecoveryPhase != sandboxstate.SandboxRecoveryPhaseUnset {
		t.Fatalf("unexpected row after reattaching: status=%q phase=%q error=%q", saved.Status, saved.RecoveryPhase, saved.Error)
	}
	if len(saved.RecoveryPoints) != 1 || saved.RecoveryPoints[0].Key != row.RecoveryPoints[0].Key || len(f.exec.restoredArchives()) != 0 {
		t.Fatal("reconnecting replaced the original guest or its recorded backup")
	}
	if err := f.sbx.Wake(t.Context(), row.ID); err != nil {
		t.Fatalf("interrupted save blocked project readers: %v", err)
	}
}

func TestFailedArchiveReopensProjectWithoutReleasingGuest(t *testing.T) {
	f := newStopFixture(t)
	f.stop(t)
	f.resume(t)
	row := f.recovery(t)
	f.fg.OnStop = func() { t.Error("failed archive triggered a stop") }
	f.fg.OnConfirmStop = f.fg.OnStop
	f.exec.failTar = true
	if err := f.sbx.Stop(t.Context(), row.ID); err == nil {
		t.Fatal("archive failure was ignored")
	}
	if err := f.sbx.Wake(t.Context(), row.ID); err != nil {
		t.Fatalf("failed archive blocked project readers: %v", err)
	}
	saved := f.recovery(t)
	point, ok := residentRecord(saved).LatestRecoveryPoint()
	if !ok || point.Key != row.RecoveryPoints[0].Key || saved.Error == "" || len(f.exec.restoredArchives()) != 1 {
		t.Fatal("failed archive replaced the live guest, lost its previous point or hid the error")
	}
}

func TestWakeAfterProviderPausedDuringArchive(t *testing.T) {
	f := newStopFixture(t)
	ctx := t.Context()
	f.fg.Driver = gateway.DriverE2B
	f.fg.OnStop = func() { t.Error("wake requested another snapshot") }
	row := f.recovery(t)
	records := sandboxrecords.NewRecords(f.db)
	if err := records.AcquireWorkspace(ctx, row.ID, "save", true, workspaceLease); err != nil {
		t.Fatal(err)
	}
	if err := records.BeginSave(row.ID, "save", sandboxstate.SandboxRecoveryKindSnapshot); err != nil {
		t.Fatal(err)
	}
	if err := records.ReleaseWorkspace(ctx, row.ID, "save"); err != nil {
		t.Fatal(err)
	}
	f.fg.SetStatus(row.Name, string(sandboxstate.SandboxObservationStopped))
	if err := f.sbx.Wake(ctx, row.ID); err != nil {
		t.Fatal(err)
	}
	if saved := f.recovery(t); saved.Status != sandboxstate.SandboxStatusRunning || saved.RecoveryPhase != sandboxstate.SandboxRecoveryPhaseUnset {
		t.Fatal("archive phase survived a provider resume")
	}
}

func TestSandboxResumeReportsGoneWithoutStartingOrChangingTheRow(t *testing.T) {
	f := newStopFixture(t)
	row := f.recovery(t)
	f.fg.SetStatus(row.Name, string(sandboxstate.SandboxObservationNotFound))
	guest, warm, err := f.sbx.ensureObserved(t.Context(), f.observedByName(t, row.Name))
	if !errors.Is(err, sandboxapi.ErrConversationSandboxGone) || warm || guest != nil {
		t.Fatalf("missing guest result: attached=%t warm=%t err=%v", guest != nil, warm, err)
	}
	saved := f.recovery(t)
	if saved.Status != row.Status || saved.RecoveryPhase != row.RecoveryPhase || saved.Error != row.Error {
		t.Fatalf("missing guest changed the row: status=%q phase=%q error=%q", saved.Status, saved.RecoveryPhase, saved.Error)
	}
	if observed, err := f.sbx.Manager().ProbeStatus(context.Background(), row.Name); err != nil || observed != string(sandboxstate.SandboxObservationNotFound) {
		t.Fatalf("missing guest was started: observed=%q err=%v", observed, err)
	}
}
