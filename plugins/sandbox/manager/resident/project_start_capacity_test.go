package resident

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

func TestFailedProjectReservationReleasesAndReacquiresCapacity(t *testing.T) {
	db := newTestDB(t)
	svc := newSandboxService(t, db, &dockerState{failRun: true})
	svc.SetMaxSandboxes(1)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	first, err := svc.ProjectSandbox(ctx, "alice", "failed", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.WaitReady(ctx, first.ID, nil); err == nil {
		t.Fatal("rejected launch reported ready")
	}
	if c, err := svc.Capacity(); err != nil || c.Used != 0 {
		t.Fatalf("failed reservation blocked quota: %+v %v", c, err)
	}

	svc = newSandboxService(t, db, &dockerState{})
	svc.SetMaxSandboxes(1)
	other, err := svc.ProjectSandbox(ctx, "alice", "other", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.WaitReady(ctx, other.ID, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ProjectSandbox(ctx, "alice", "failed", nil); !errors.Is(err, sandboxapi.ErrCapacity) {
		t.Fatalf("retry skipped quota: %v", err)
	}
	if err := svc.Destroy(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	retried, err := svc.ProjectSandbox(ctx, "alice", "failed", nil)
	if err != nil || retried.ID != first.ID || retried.Name == first.Name {
		t.Fatalf("bad retry %+v %v", retried, err)
	}
	if err := svc.WaitReady(ctx, first.ID, nil); err != nil {
		t.Fatal(err)
	}
	if c, err := svc.Capacity(); err != nil || c.Used != 1 {
		t.Fatalf("retry did not reserve: %+v %v", c, err)
	}
}

func TestLostCreateResponseKeepsReservationUntilVerified(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{failPs: true, failRun: true}
	svc := newSandboxService(t, db, ds)
	svc.SetMaxSandboxes(1)
	row := sandboxrecord.Resident{Name: "reservation", ProjectOwner: "alice", ProjectID: "shop", Status: sandboxstate.SandboxStatusCreating, Token: "initial"}
	if err := svc.createSandboxRow(&row); err != nil {
		t.Fatal(err)
	}
	svc.startProject(row, "")
	check := func() {
		t.Helper()
		got, err := svc.ProjectSandbox(t.Context(), "alice", "shop", nil)
		if err != nil || got.Name != row.Name || got.Token != row.Token || got.StartState != sandboxstate.SandboxStartChecking {
			t.Fatalf("replaced uncertain launch: %+v %v", got, err)
		}
		if _, err := svc.ProjectSandbox(t.Context(), "alice", "other", nil); !errors.Is(err, sandboxapi.ErrCapacity) {
			t.Fatalf("unverified release freed a slot: %v", err)
		}
	}
	check()
	ds.fg.FailList = false
	ds.fg.SetStatus("actual", "pending")
	ds.fg.SetLabel("actual", gateway.CorrelationNameKey(), row.Name)
	svc.RecoverProjectSandboxes(t.Context())
	check()
	ds.fg.SetStatus("actual", "running")
	svc.conversationBridgeReady = func(context.Context, *gateway.Sandbox) error { return errors.New("preparing") }
	svc.RecoverProjectSandboxes(t.Context())
	check()
	svc.conversationBridgeReady = bridgeAlwaysReady
	svc.RecoverProjectSandboxes(t.Context())
	got, err := svc.Get(row.ID)
	if err != nil || got.Name != sandboxtest.LocalID("actual") || got.Status != sandboxstate.SandboxStatusRunning || got.StartState != sandboxstate.SandboxStartNormal || got.Token != row.Token {
		t.Fatalf("did not adopt lost response: %+v %v", got, err)
	}
}

func TestStartupRetriesIncompleteInventoryAndProtectsReplacement(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{failPs: true}
	svc := newSandboxService(t, db, ds)
	row := sandboxrecord.Resident{Name: "reservation", ProjectOwner: "alice", ProjectID: "shop", Status: sandboxstate.SandboxStatusCreating}
	if err := svc.createSandboxRow(&row); err != nil {
		t.Fatal(err)
	}
	svc.ReconcileOnStartup(t.Context())
	if c, err := svc.Capacity(); err != nil || c.Used != 1 {
		t.Fatalf("failed list returned quota %+v, %v", c, err)
	}
	ds.fg.FailList = false
	svc.RecoverProjectSandboxes(t.Context())
	if c, err := svc.Capacity(); err != nil || c.Used != 0 {
		t.Fatalf("absent allocation held quota %+v %v", c, err)
	}
	records := sandboxrecords.NewRecords(db)
	replacement := row
	replacement.Name = "replacement"
	if err := svc.admitSandbox(func(ctx context.Context) error { return records.RetryProjectStart(ctx, row.Name, &replacement) }); err != nil {
		t.Fatal(err)
	}
	if changed, err := records.FailStart(row.ID, row.Name, "stale", true); err != nil || changed {
		t.Fatalf("stale failure: changed=%v err=%v", changed, err)
	}
	if changed, err := records.CompleteStart(row.ID, row.Name, "stale", sandboxapi.ResidentServices{}, "", time.Now()); err != nil || changed {
		t.Fatalf("stale adoption: changed=%v err=%v", changed, err)
	}
	svc.RecoverProjectSandboxes(t.Context())
	if saved, err := svc.Get(row.ID); err != nil || saved.Name != replacement.Name || saved.Status != sandboxstate.SandboxStatusCreating {
		t.Fatalf("lost current launch: %+v %v", saved, err)
	}
}

func TestAdmissionRechecksLostAllocationAfterGatewayReturns(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{failPs: true, failRun: true}
	svc := newSandboxService(t, db, ds)
	svc.SetMaxSandboxes(1)
	row := sandboxrecord.Resident{Name: "unknown", ProjectOwner: "alice", ProjectID: "shop", Status: sandboxstate.SandboxStatusCreating, Token: "initial"}
	if err := svc.createSandboxRow(&row); err != nil {
		t.Fatal(err)
	}
	svc.startProject(row, "")
	if c, err := svc.Capacity(); err != nil || c.Used != 1 {
		t.Fatalf("unverified launch freed quota: %+v %v", c, err)
	}
	ds.fg.FailList, ds.fg.FailCreate = false, false
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	other, err := svc.ProjectSandbox(ctx, "alice", "other", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.WaitReady(ctx, other.ID, nil); err != nil {
		t.Fatal(err)
	}
	if saved, err := svc.Get(row.ID); err != nil || saved.StartState != sandboxstate.SandboxStartReleased || saved.Status != sandboxstate.SandboxStatusError {
		t.Fatalf("unclaimed allocation not released: %+v %v", saved, err)
	}
	inventory := svc.Manager().ManagedInventory(ctx)
	if guests, err := inventory.Guests, inventory.Err(); err != nil || len(guests) != 1 {
		t.Fatalf("expected a single guest: %d %v", len(guests), err)
	}
}

func TestStartupAdoptsPausedGuestsWithoutHoldingQuota(t *testing.T) {
	for _, state := range []sandboxstate.SandboxStatus{sandboxstate.SandboxStatusRunning, sandboxstate.SandboxStatusCreating, sandboxstate.SandboxStatusError} {
		t.Run(string(state), func(t *testing.T) {
			ctx := t.Context()
			ds := &dockerState{}
			svc := newSandboxService(t, newTestDB(t), ds)
			svc.SetMaxSandboxes(1)
			row := sandboxrecord.Resident{Name: "original", ProjectOwner: "alice", ProjectID: "shop", Token: "kept",
				Status: state}
			actual := sandboxtest.LocalID(row.Name)
			if state == sandboxstate.SandboxStatusRunning {
				row.Name = actual
			} else {
				actual = sandboxtest.LocalID("retained")
				row.StartState = sandboxstate.SandboxStartChecking
			}
			if err := svc.createSandboxRow(&row); err != nil {
				t.Fatal(err)
			}
			ds.fg.Driver = "e2b"
			ds.fg.SetStatus(actual, "stopped")
			ds.fg.SetLabel(actual, gateway.CorrelationNameKey(), row.Name)
			svc.ReconcileOnStartup(ctx)
			svc.RecoverProjectSandboxes(ctx)
			if cap, err := svc.Capacity(); err != nil || cap.Used != 0 {
				t.Fatalf("paused guest took quota: %+v %v", cap, err)
			}
			got, err := svc.ProjectSandbox(ctx, "alice", "shop", nil)
			if err != nil || got.Status != sandboxstate.SandboxStatusStopped || got.StartState != sandboxstate.SandboxStartNormal ||
				got.ID != row.ID || got.Name != actual || got.Token != row.Token {
				t.Fatalf("lost the paused instance: %+v, %v", got, err)
			}
			if err := svc.Wake(ctx, row.ID); err != nil {
				t.Fatal(err)
			}
			if cap, err := svc.Capacity(); err != nil || cap.Used != 1 {
				t.Fatalf("did not reserve capacity on resume: %+v %v", cap, err)
			}
		})
	}
}

func TestProjectSetupProtectsGuestWithoutBlockingTurns(t *testing.T) {
	svc := newSandboxService(t, newTestDB(t), &dockerState{})
	ctx := t.Context()
	_, release, err := svc.AcquireProject(ctx, "alice", "shop", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	row, err := svc.ProjectSandbox(ctx, "alice", "shop", nil)
	if err != nil {
		t.Fatal(err)
	}
	admission, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := svc.Wake(admission, row.ID); err != nil {
		t.Fatalf("turn admission blocked behind setup: %v", err)
	}
	_, second, err := svc.AcquireProject(admission, "alice", "shop", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer second()
	release()
	release()
	if !svc.modelBusy(row) || svc.Reclaim(ctx, row.ID) == nil || svc.Destroy(ctx, row.ID) == nil {
		t.Fatal("guest was not protected for the remaining operation")
	}
	second()
	if svc.modelBusy(row) {
		t.Fatal("finished setup still holds the guest")
	}
}
