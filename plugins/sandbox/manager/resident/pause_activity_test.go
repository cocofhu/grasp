package resident

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	sandboxcodes "github.com/cocofhu/grasp/plugins/sandbox/api/errcodes"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

func TestPauseRechecksWorkBeforeRelease(t *testing.T) {
	for _, tc := range []struct {
		name      string
		driver    gateway.Driver
		automatic bool
		at        int
		state     gateway.GuestActivity
	}{
		{"interactive snapshot", gateway.DriverE2B, false, 1, gateway.GuestActivity{Interaction: true}},
		{"interactive idle", gateway.DriverE2B, true, 1, gateway.GuestActivity{Interaction: true}},
		{"late interaction", gateway.DriverE2B, true, 2, gateway.GuestActivity{Interaction: true}},
		{"late approval", gateway.DriverE2B, true, 2, gateway.GuestActivity{Model: true}},
		{"late receipt", gateway.DriverDocker, false, 2, gateway.GuestActivity{Model: true}},
		{"sealed interaction", gateway.DriverDocker, false, 4, gateway.GuestActivity{Interaction: true}},
		{"sealed writer", gateway.DriverDocker, false, 4, gateway.GuestActivity{Background: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newStopFixture(t)
			f.fg.Driver = tc.driver
			id := f.recovery(t).ID
			old := expireModelIdle(t, f.sbx, id)
			var stops atomic.Int32
			if tc.driver == gateway.DriverE2B {
				f.fg.OnStop = func() { stops.Add(1) }
			} else {
				f.fg.OnConfirmStop = func() { stops.Add(1) }
			}
			probes := 0
			f.fg.Activity = func() (gateway.GuestActivity, error) {
				probes++
				if probes >= tc.at {
					return tc.state, nil
				}
				return gateway.GuestActivity{}, nil
			}
			if tc.automatic {
				f.sbx.idleSweep.Sweep(t.Context())
			} else {
				assertPauseConflict(t, f.sbx.Stop(t.Context(), id))
			}
			row := f.recovery(t)
			if probes < tc.at || row.Status != sandboxstate.SandboxStatusRunning || row.RecoveryPhase != "" || stops.Load() != 0 {
				t.Fatalf("probes=%d status=%s phase=%s stops=%d", probes, row.Status, row.RecoveryPhase, stops.Load())
			}
			if row.ModelActiveAt == nil || row.ModelActiveAt.After(old) != tc.state.Model {
				t.Fatalf("model clock = %v, previous value %v", row.ModelActiveAt, old)
			}
			f.fg.Activity = nil
			if tc.automatic {
				expireModelIdle(t, f.sbx, id)
				f.sbx.idleSweep.Sweep(t.Context())
			} else {
				f.stop(t)
			}
			if stops.Load() != 1 || f.recovery(t).Status != sandboxstate.SandboxStatusStopped {
				t.Fatal("idle guest was not released exactly once")
			}
		})
	}
}

func assertPauseConflict(t *testing.T, err error) {
	t.Helper()
	var coded *apperr.Error
	if !errors.Is(err, sandboxapi.ErrWorkspaceBusy) || !errors.As(err, &coded) || coded.Status != http.StatusConflict || coded.Code != sandboxcodes.SandboxWorkspaceBusy {
		t.Fatalf("expected workspace conflict, got %v", err)
	}
}

func TestSnapshotRetryRechecksLiveGuest(t *testing.T) {
	f := newStopFixture(t)
	f.fg.Driver = gateway.DriverE2B
	id := f.recovery(t).ID
	f.fg.FailStop = true
	if err := f.sbx.Stop(t.Context(), id); err == nil || f.recovery(t).RecoveryPhase != sandboxstate.SandboxRecoveryPhaseReleasing {
		t.Fatal("missing release to retry")
	}
	f.fg.FailStop = false
	var stops atomic.Int32
	f.fg.OnStop = func() { stops.Add(1) }
	f.exec.setGuestBusy(true)
	f.sbx.RetryRecoveryCleanup(t.Context())
	if stops.Load() != 0 || f.recovery(t).RecoveryPhase != sandboxstate.SandboxRecoveryPhaseReleasing {
		t.Fatal("retry ignored the running Worker or lost the durable intent")
	}
	f.exec.setGuestBusy(false)
	f.sbx.RetryRecoveryCleanup(t.Context())
	if stops.Load() != 1 || f.recovery(t).Status != sandboxstate.SandboxStatusStopped {
		t.Fatal("retry did not release the idle guest")
	}
}

func TestPauseWhilePeerHasUncommittedWorkspaceWrite(t *testing.T) {
	f := newStopFixture(t)
	f.fg.Driver = gateway.DriverE2B
	id := f.recovery(t).ID
	peer := newSandboxService(t, f.db, &dockerState{})
	peer.mgr = f.sbx.mgr
	_, release, err := f.sbx.AcquireProject(t.Context(), "alice", "project", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	dir := t.TempDir()
	tmp := filepath.Join(dir, "pending")
	if err := os.WriteFile(tmp, []byte("result"), 0600); err != nil {
		t.Fatal(err)
	}
	expireModelIdle(t, peer, id)
	peer.idleSweep.Sweep(t.Context())
	if result, err := peer.CleanupIdle(t.Context(), "alice"); err != nil || result != (sandboxapi.CleanupResult{Skipped: 1}) {
		t.Fatal(result, err)
	}
	if err := peer.Stop(t.Context(), id); !errors.Is(err, sandboxapi.ErrWorkspaceBusy) || f.recovery(t).Status != sandboxstate.SandboxStatusRunning {
		t.Fatalf("release during write: %v", err)
	}
	if err := os.Rename(tmp, filepath.Join(dir, "committed")); err != nil {
		t.Fatal(err)
	}
	release()
	expireModelIdle(t, peer, id)
	peer.idleSweep.Sweep(t.Context())
	if f.recovery(t).Status != sandboxstate.SandboxStatusStopped {
		t.Fatal("guest retained after commit")
	}
}
