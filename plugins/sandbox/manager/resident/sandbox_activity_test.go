package resident

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

// expireModelIdle moves the sandbox's model idle interval past the TTL.
func expireModelIdle(t *testing.T, s *SandboxService, id uint) time.Time {
	t.Helper()
	old := s.db.NowFunc().UTC().Add(-s.IdleTTL() - time.Minute)
	s.mu.Lock()
	delete(s.modelActive, id)
	s.mu.Unlock()
	if err := s.db.Model(&sandboxschema.Sandbox{}).Where("id = ?", id).Update("model_active_at", old).Error; err != nil {
		t.Fatal(err)
	}
	return old
}

func TestIdleSweepReadsLatestActivityNotStaleCandidate(t *testing.T) {
	f := newStopFixture(t)
	row := f.recovery(t)
	old := expireModelIdle(t, f.sbx, row.ID)
	row.ModelActiveAt = &old
	f.sbx.MarkModelActivity(row.ID)
	f.sbx.idleSweep.SweepRows(context.Background(), []sandboxrecord.Resident{*residentRecord(row)})
	if fresh := f.recovery(t); fresh.Status != "running" {
		t.Fatal("stale sweep reclaimed active sandbox")
	}
}

func TestIdleSavedConversationDoesNotWakeInBackground(t *testing.T) {
	f := newStopFixture(t)
	f.fg.Driver = "e2b"
	row := f.recovery(t)
	expireModelIdle(t, f.sbx, row.ID)
	f.sbx.idleSweep.Sweep(context.Background())
	f.sbx.RecoverProjectSandboxes(context.Background())
	if row := f.recovery(t); row.Status != "stopped" {
		t.Fatalf("idle recovery woke itself: %s", row.Status)
	}
	if f.row(t).Status != sessionstate.Running {
		t.Fatal("automatic idle save closed the conversation")
	}
}

func TestPausedVMReleasesCapacityWithoutCompletingRecoveryIntent(t *testing.T) {
	f := newStopFixture(t)
	row := f.recovery(t)
	f.fg.Driver = "e2b"
	f.fg.SetStatus(row.Name, "stopped")
	f.fg.FailStop = true
	if err := f.sbx.Reclaim(context.Background(), row.ID); err == nil {
		t.Fatal("incomplete snapshot operation reported success")
	}
	if row := f.recovery(t); row.Status != "stopped" || row.RecoveryPhase != "releasing" || row.Error == "" {
		t.Fatalf("incomplete recovery intent lost: status=%s phase=%s error=%q", row.Status, row.RecoveryPhase, row.Error)
	}
	capacity, _ := f.sbx.Capacity()
	if capacity.Used != 0 {
		t.Fatal("provider-confirmed paused workload occupied compute capacity")
	}
	if _, _, err := f.sbx.EnsureRunning(context.Background(), row.ID); err == nil {
		t.Fatal("wake bypassed the incomplete recovery operation")
	}
	f.fg.FailStop = false
	f.sbx.RetryRecoveryCleanup(context.Background())
	if row := f.recovery(t); row.Status != "stopped" || row.RecoveryPhase != "" || row.Error != "" {
		t.Fatalf("retry did not finish recovery: status=%s phase=%s error=%q", row.Status, row.RecoveryPhase, row.Error)
	}
}

func TestFailedSaveCannotOverwriteStillRunningWorkspace(t *testing.T) {
	f := newStopFixture(t)
	f.stop(t)
	row := f.recovery(t)
	// The archive is durable, but the provider never stopped the original VM
	// and its status endpoint was unavailable while the save failed.
	f.fg.SetStatus(row.Name, "running")
	f.db.Model(&sandboxschema.Sandbox{}).Where("id = ?", row.ID).Update("status", "saving")
	if _, warm, err := f.sbx.EnsureRunning(context.Background(), row.ID); err != nil || !warm {
		t.Fatalf("original guest not retained: warm=%v err=%v", warm, err)
	}
	if len(f.exec.restoredArchives()) != 0 {
		t.Fatal("an old archive overwrote the original running workspace")
	}
}

func TestCancellationSeparatesProviderComputeStatusFromBackupCleanup(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		probeFailure bool
		released     bool
	}{
		{name: "running", status: "running"},
		{name: "paused", status: "stopped", released: true},
		{name: "absent", status: "not_found", released: true},
		{name: "unavailable", status: "not_found", probeFailure: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newStopFixture(t)
			row := f.recovery(t)
			f.fg.Driver = "e2b"
			f.fg.FailDelete = true
			f.fg.SetStatus(row.Name, tc.status)
			f.fg.FailStatus = tc.probeFailure
			if err := f.sbx.CancelSandbox(context.Background(), row.ID); err == nil {
				t.Fatal("pending snapshot cleanup reported success")
			}
			pending := f.recovery(t)
			if !pending.CleanupPending || (pending.Status == "stopped") != tc.released {
				t.Fatalf("unproven deletion status=%s pending=%v", pending.Status, pending.CleanupPending)
			}
			wantUsed := 1
			if tc.released {
				wantUsed = 0
			}
			if capacity, err := f.sbx.Capacity(); err != nil || capacity.Used != wantUsed {
				t.Fatalf("capacity=%+v err=%v want=%d", capacity, err, wantUsed)
			}
			if _, _, err := f.sbx.EnsureRunning(context.Background(), row.ID); err == nil {
				t.Fatal("cancelled sandbox could be resumed")
			}
			f.fg.FailDelete, f.fg.FailStatus = false, false
			f.sbx.RetryRecoveryCleanup(context.Background())
			if _, err := f.sbx.Get(row.ID); err == nil {
				t.Fatal("successful API cleanup retry kept deletion intent")
			}
		})
	}
}

func TestIdleActivityUsesPrimaryClockAcrossControllers(t *testing.T) {
	for _, activity := range []string{"keep-alive disabled", "model"} {
		t.Run(activity, func(t *testing.T) {
			f := newStopFixture(t)
			f.fg.Driver = gateway.DriverE2B
			peer := newSandboxService(t, f.db, &dockerState{})
			peer.mgr = f.sbx.mgr
			id := f.recovery(t).ID
			f.sbx.SetIdleTTL(time.Minute)
			expireModelIdle(t, f.sbx, id)
			if activity == "keep-alive disabled" {
				f.keepAlive(t, true)
			}
			wall := time.Now()
			synctest.Test(t, func(t *testing.T) {
				time.Sleep(wall.Add(-2 * time.Minute).Sub(time.Now()))
				if activity == "model" {
					peer.MarkModelActivity(id)
				} else if err := peer.SetKeepAlive(t.Context(), id, false); err != nil {
					t.Fatal(err)
				}
			})
			row := f.recovery(t)
			if row.ModelActiveAt == nil || row.KeepAlive || row.ModelActiveAt.Before(wall.Add(-time.Second)) {
				t.Fatalf("wrong idle interval: %v", row.ModelActiveAt)
			}
			f.sbx.idleSweep.Sweep(t.Context())
			if got := f.recovery(t); got.Status != sandboxstate.SandboxStatusRunning {
				t.Fatalf("fresh activity lost across controllers: %s", got.Status)
			}
		})
	}
}

func TestFastControllerCannotAdvanceAnIdleDeadline(t *testing.T) {
	f := newStopFixture(t)
	f.sbx.SetIdleTTL(time.Minute)
	id := f.recovery(t).ID
	f.sbx.MarkModelActivity(id)
	row := residentRecord(f.recovery(t))
	row.RecoveryKind = sandboxstate.SandboxRecoveryKindSnapshot
	attempted := false
	f.sbx.reclaimWithGuest = func(context.Context, sandboxops.ReclaimTarget, bool) error {
		attempted = true
		return nil
	}

	fast := time.Now().Add(2 * time.Minute)
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(fast.Sub(time.Now()))
		f.sbx.idleSweep.SweepRows(t.Context(), []sandboxrecord.Resident{*row})
		if err := f.sbx.reclaimLocked(t.Context(), id, true); err == nil || attempted {
			t.Fatal("the controller clock allowed a premature automatic release")
		}
	})
}
