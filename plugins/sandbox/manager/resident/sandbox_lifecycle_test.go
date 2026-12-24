package resident

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

func (w *workspaceExec) trimCount() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.trims)
}

func (w *workspaceExec) setGuestBusy(busy bool) {
	w.mu.Lock()
	w.guestBusy = busy
	w.mu.Unlock()
}

func TestAccessDoesNotExtendModelIdleInterval(t *testing.T) {
	f := newStopFixture(t)
	f.fg.Driver = "e2b"
	row := f.recovery(t)
	expireModelIdle(t, f.sbx, row.ID)
	f.sbx.TouchActivity(row.ID) // IDE, preview or page traffic
	f.sbx.idleSweep.Sweep(context.Background())
	if got := f.recovery(t); got.Status != "stopped" {
		t.Fatalf("access traffic kept an idle sandbox: %s", got.Status)
	}
}

func TestGuestTurnBlocksReclaimAndRestartsInterval(t *testing.T) {
	f := newStopFixture(t)
	f.fg.Driver = "e2b"
	row := f.recovery(t)
	old := expireModelIdle(t, f.sbx, row.ID)
	f.exec.setGuestBusy(true)
	f.sbx.idleSweep.Sweep(context.Background())
	got := f.recovery(t)
	if got.Status != "running" || got.ModelActiveAt == nil || !got.ModelActiveAt.After(old) {
		t.Fatalf("guest turn must keep the sandbox and restart its interval: %+v", got)
	}
}

func TestBackgroundOnlyPreservesModelIdleDeadline(t *testing.T) {
	for _, tc := range []struct {
		name      string
		driver    gateway.Driver
		startAt   int32
		probeFail bool
		stop      bool
	}{
		{"snapshot", gateway.DriverE2B, 1, false, true},
		{"snapshot late job", gateway.DriverE2B, 2, false, true},
		{"unknown", gateway.DriverE2B, 1, true, false},
		{"unknown on recheck", gateway.DriverE2B, 2, true, false},
		{"files", gateway.DriverDocker, 1, false, false},
		{"files late job", gateway.DriverDocker, 2, false, false},
		{"files before seal", gateway.DriverDocker, 3, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newStopFixture(t)
			f.fg.Driver = tc.driver
			row := f.recovery(t)
			old := expireModelIdle(t, f.sbx, row.ID)
			var probes, stops atomic.Int32
			if tc.driver == gateway.DriverE2B {
				f.fg.OnStop = func() { stops.Add(1) }
			} else {
				f.fg.OnConfirmStop = func() { stops.Add(1) }
			}
			f.fg.Activity = func() (gateway.GuestActivity, error) {
				if probes.Add(1) < tc.startAt {
					return gateway.GuestActivity{}, nil
				}
				if tc.probeFail {
					return gateway.GuestActivity{}, errors.New("worker unreachable")
				}
				return gateway.GuestActivity{Background: true}, nil
			}
			if tc.driver == gateway.DriverE2B {
				f.sbx.idleSweep.Sweep(t.Context())
			} else if err := f.sbx.Stop(t.Context(), row.ID); err == nil {
				t.Fatal("file backup released a busy workspace")
			}
			got := f.recovery(t)
			wantStops, wantStatus := int32(0), sandboxstate.SandboxStatusRunning
			if tc.stop {
				wantStops, wantStatus = 1, sandboxstate.SandboxStatusStopped
			}
			if probes.Load() < tc.startAt || stops.Load() != wantStops || got.Status != wantStatus {
				t.Fatalf("probes=%d stops=%d status=%s", probes.Load(), stops.Load(), got.Status)
			}
			if got.ModelActiveAt == nil || !got.ModelActiveAt.Equal(old) {
				t.Fatalf("background job or probe failure reset model activity: %v, want %v", got.ModelActiveAt, old)
			}
		})
	}
}

func TestControlPlaneTurnRefreshesPersistedInterval(t *testing.T) {
	f := newStopFixture(t)
	f.fg.Driver = "e2b"
	row := f.recovery(t)
	old := expireModelIdle(t, f.sbx, row.ID)
	f.sbx.conversationBusy = func(uint) bool { return true }
	f.sbx.idleSweep.Sweep(context.Background())
	got := f.recovery(t)
	if got.Status != "running" || got.ModelActiveAt == nil || !got.ModelActiveAt.After(old) {
		t.Fatalf("a running turn must be persisted as model activity: %+v", got)
	}
}

func TestProjectKeepAliveSkipsAutomaticReclaimOnly(t *testing.T) {
	f := newStopFixture(t)
	f.fg.Driver = "e2b"
	row := f.recovery(t)
	f.keepAlive(t, true)
	expireModelIdle(t, f.sbx, row.ID)
	f.sbx.idleSweep.Sweep(context.Background())
	got := f.recovery(t)
	if got.Status != "running" {
		t.Fatalf("keep-alive sandbox was reclaimed: %s", got.Status)
	}
	if f.sbx.view(context.Background(), residentRecord(got)).DestroyAt != nil {
		t.Fatal("keep-alive sandbox must not show a reclaim deadline")
	}

	// Turning it back on grants a full interval instead of reclaiming at once.
	f.keepAlive(t, false)
	f.sbx.idleSweep.Sweep(context.Background())
	if got := f.recovery(t); got.Status != "running" {
		t.Fatalf("disabling keep-alive reclaimed immediately: %s", got.Status)
	}
	expireModelIdle(t, f.sbx, row.ID)
	f.sbx.idleSweep.Sweep(context.Background())
	if got := f.recovery(t); got.Status != "stopped" {
		t.Fatalf("idle sandbox not reclaimed after keep-alive was removed: %s", got.Status)
	}
}

func TestManualStopIgnoresKeepAlive(t *testing.T) {
	f := newStopFixture(t)
	row := f.recovery(t)
	f.keepAlive(t, true)
	if err := f.sbx.Reclaim(context.Background(), row.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.recovery(t); got.Status != "stopped" {
		t.Fatalf("manual stop must still work: %s", got.Status)
	}
}

func TestMemoryTrimRunsOnIdleE2BGuests(t *testing.T) {
	f := newStopFixture(t)
	row := f.recovery(t)
	f.fg.Driver = "e2b"
	f.sbx.memoryTrim = MemoryTrimPolicy{IdleAfter: 10 * time.Minute, Interval: 30 * time.Minute, MinCacheMiB: 1024}
	now := time.Now()

	f.sbx.maybeTrimMemory(context.Background(), *residentRecord(row), now)
	if f.exec.trimCount() != 0 {
		t.Fatal("trimmed before the idle delay")
	}
	idle := f.sbx.modelIdleSince(residentRecord(row)).Add(11 * time.Minute)
	f.sbx.maybeTrimMemory(context.Background(), *residentRecord(row), idle)
	waitFor(t, "first trim", func() bool { return f.exec.trimCount() == 1 })
	waitFor(t, "trim finished", func() bool {
		f.sbx.mu.Lock()
		defer f.sbx.mu.Unlock()
		return !f.sbx.memoryTrims[row.ID].running
	})
	f.sbx.maybeTrimMemory(context.Background(), *residentRecord(row), idle.Add(5*time.Minute))
	time.Sleep(20 * time.Millisecond)
	if f.exec.trimCount() != 1 {
		t.Fatal("trimmed again inside the interval")
	}
	f.sbx.maybeTrimMemory(context.Background(), *residentRecord(row), idle.Add(31*time.Minute))
	waitFor(t, "second trim", func() bool { return f.exec.trimCount() == 2 })
	f.exec.mu.Lock()
	got := f.exec.trims[0]
	f.exec.mu.Unlock()
	if got != "'sh' '-s' '--' '1024'" {
		t.Fatalf("trim command = %q", got)
	}
}

func TestMemoryTrimSkipsContainersAndDisabledPolicy(t *testing.T) {
	f := newStopFixture(t)
	row := f.recovery(t)
	idle := f.sbx.modelIdleSince(residentRecord(row)).Add(time.Hour)

	f.sbx.memoryTrim = MemoryTrimPolicy{}
	f.sbx.maybeTrimMemory(context.Background(), *residentRecord(row), idle)

	f.sbx.memoryTrim = MemoryTrimPolicy{IdleAfter: time.Minute, Interval: time.Minute, MinCacheMiB: 1}
	f.sbx.maybeTrimMemory(context.Background(), *residentRecord(row), idle) // docker driver
	waitFor(t, "driver resolved", func() bool {
		f.sbx.mu.Lock()
		defer f.sbx.mu.Unlock()
		st := f.sbx.memoryTrims[row.ID]
		return st != nil && !st.running && st.kind == "files"
	})
	f.sbx.maybeTrimMemory(context.Background(), *residentRecord(row), idle.Add(time.Hour))
	time.Sleep(20 * time.Millisecond)
	if f.exec.trimCount() != 0 {
		t.Fatal("container guests share the host kernel and must never be trimmed")
	}
}

func TestSweepTrimsIdleKeepAliveSandbox(t *testing.T) {
	f := newStopFixture(t)
	row := f.recovery(t)
	f.fg.Driver = "e2b"
	f.sbx.memoryTrim = MemoryTrimPolicy{IdleAfter: time.Minute, Interval: time.Hour, MinCacheMiB: 1024}
	f.keepAlive(t, true)
	expireModelIdle(t, f.sbx, row.ID)
	f.sbx.idleSweep.Sweep(context.Background())
	waitFor(t, "trim", func() bool { return f.exec.trimCount() == 1 })
	if got := f.recovery(t); got.Status != "running" {
		t.Fatalf("keep-alive sandbox reclaimed: %s", got.Status)
	}
}

func TestProjectPolicyAndWakeDoNotRequireAnOpenChat(t *testing.T) {
	f := newStopFixture(t)
	id := f.recovery(t).ID
	ctx := t.Context()
	if err := f.sbx.SetKeepAlive(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Where("sandbox_id = ?", id).Delete(&conversationschema.Conversation{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.sbx.Stop(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := f.sbx.Wake(ctx, id); err != nil {
		t.Fatal(err)
	}
	got, err := f.sbx.Get(id)
	if err != nil || !got.KeepAlive || got.Status != sandboxstate.SandboxStatusRunning || len(f.exec.restoredArchives()) != 1 {
		t.Fatalf("wake lost project data or policy: %v", err)
	}
	if err := f.sbx.Wake(ctx, id); err != nil || len(f.exec.restoredArchives()) != 1 {
		t.Fatalf("second wake repeated project restoration: %v", err)
	}
}

func TestKeepAliveCannotRaceProjectRelease(t *testing.T) {
	f := newStopFixture(t)
	id := f.recovery(t).ID
	unlock, err := f.sbx.lockSandboxRecovery(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err = f.sbx.SetKeepAlive(ctx, id, true)
	unlock()
	if !errors.Is(err, context.Canceled) || f.recovery(t).KeepAlive {
		t.Fatalf("cancelled change bypassed recovery lock: %v", err)
	}
}
