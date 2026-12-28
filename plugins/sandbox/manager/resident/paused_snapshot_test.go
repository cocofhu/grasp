package resident

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestPausedSnapshotReclaimNeedsNoGuest(t *testing.T) {
	f := newStopFixture(t)
	row := f.recovery(t)
	f.fg.Driver = gateway.DriverE2B
	f.fg.SetStatus(row.Name, string(sandboxstate.SandboxGatewayStopped))
	if sb, err := f.sbx.Manager().AttachWithToken(t.Context(), row.Name, row.Token); err == nil || sb != nil {
		t.Fatal("attached to a suspended guest")
	}
	var stops, probes atomic.Int32
	f.fg.OnStop = func() { stops.Add(1) }
	f.fg.Activity = func() (gateway.GuestActivity, error) {
		probes.Add(1)
		return gateway.GuestActivity{}, errors.New("suspended guest has no runner")
	}
	if err := f.sbx.Reclaim(t.Context(), row.ID); err != nil {
		t.Fatal(err)
	}
	fresh := f.recovery(t)
	if fresh.Status != sandboxstate.SandboxStatusStopped || fresh.RecoveryKind != sandboxstate.SandboxRecoveryKindSnapshot ||
		fresh.RecoveryPhase != sandboxstate.SandboxRecoveryPhaseUnset || stops.Load() != 1 || probes.Load() != 0 {
		t.Fatalf("status=%s kind=%s phase=%s stops=%d activity probes=%d", fresh.Status, fresh.RecoveryKind, fresh.RecoveryPhase, stops.Load(), probes.Load())
	}
}

func TestPausedSnapshotBlocksInteractiveUntilRelease(t *testing.T) {
	f := newStopFixture(t)
	row := f.recovery(t)
	if err := f.db.Model(&sandboxschema.Sandbox{}).Where("id = ?", row.ID).Update("supports_ide", true).Error; err != nil {
		t.Fatal(err)
	}
	f.fg.Driver, f.fg.FailStop = gateway.DriverE2B, true
	f.fg.SetStatus(row.Name, string(sandboxstate.SandboxGatewayStopped))
	var starts atomic.Int32
	f.fg.OnStart = func(gateway.GWStartOptions) { starts.Add(1) }
	if err := f.sbx.Reclaim(t.Context(), row.ID); err == nil {
		t.Fatal("unfinished stop reported success")
	}
	if dial, token, err := f.sbx.IDEUpstream(t.Context(), row.ID, row.ProjectOwner); err == nil || dial != nil || token != "" {
		t.Fatal("editor bypassed release intent")
	}
	if term, err := f.sbx.OpenTerminal(t.Context(), row.ID, row.ProjectOwner, ""); err == nil || term != nil {
		t.Fatal("terminal bypassed release intent")
	}
	if fresh := f.recovery(t); starts.Load() != 0 || fresh.RecoveryPhase != sandboxstate.SandboxRecoveryPhaseReleasing {
		t.Fatalf("starts=%d phase=%s", starts.Load(), fresh.RecoveryPhase)
	}
}

func TestReclaimRequiresConfirmedSnapshotPause(t *testing.T) {
	for _, tc := range []struct {
		name               string
		driver             gateway.Driver
		status             sandboxstate.SandboxObservationStatus
		failStatus, resume bool
	}{
		{"files", gateway.DriverDocker, sandboxstate.SandboxObservationStopped, false, false},
		{"missing", gateway.DriverE2B, sandboxstate.SandboxObservationNotFound, false, false},
		{"pending", gateway.DriverE2B, sandboxstate.SandboxObservationPending, false, false},
		{"unavailable", gateway.DriverE2B, sandboxstate.SandboxObservationStopped, true, false},
		{"resumed during save", gateway.DriverE2B, sandboxstate.SandboxObservationStopped, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newStopFixture(t)
			row := f.recovery(t)
			f.fg.Driver, f.fg.FailStatus = tc.driver, tc.failStatus
			f.fg.SetStatus(row.Name, string(tc.status))
			var stops atomic.Int32
			f.fg.OnStop = func() { stops.Add(1) }
			if tc.resume {
				reclaim := f.sbx.reclaimWithGuest
				f.sbx.reclaimWithGuest = func(ctx context.Context, target sandboxops.ReclaimTarget, automatic bool) error {
					begin := target.BeginSave
					target.BeginSave = func(kind string) error {
						f.fg.SetStatus(row.Name, string(sandboxstate.SandboxGatewayRunning))
						return begin(kind)
					}
					return reclaim(ctx, target, automatic)
				}
			}
			if err := f.sbx.Reclaim(t.Context(), row.ID); err == nil {
				t.Fatal("unconfirmed pause authorized release")
			}
			fresh := f.recovery(t)
			if stops.Load() != 0 || fresh.Status != sandboxstate.SandboxStatusRunning || fresh.RecoveryPhase != sandboxstate.SandboxRecoveryPhaseUnset {
				t.Fatalf("status=%s phase=%s stops=%d", fresh.Status, fresh.RecoveryPhase, stops.Load())
			}
		})
	}
}
