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
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestLateAllocationRetainsCapacityUntilProviderConfirmsCleanup(t *testing.T) {
	for _, cause := range []string{"list", "delete", "rejected"} {
		t.Run(cause, func(t *testing.T) { checkLateAllocationCleanup(t, cause) })
	}
}

func checkLateAllocationCleanup(t *testing.T, cause string) {
	db := newTestDB(t)
	state := &dockerState{}
	creator := newSandboxService(t, db, state)
	peer := newSandboxService(t, db, &dockerState{})
	peer.mgr = creator.mgr
	peer.SetMaxSandboxes(1)
	ctx := t.Context()
	row := sandboxrecord.Resident{Name: "late", ProjectID: "shop", ProjectOwner: "alice",
		Token: "test", Status: sandboxstate.SandboxStatusCreating, StartState: sandboxstate.SandboxStartAllocating}
	if err := creator.createSandboxRow(&row); err != nil {
		t.Fatal(err)
	}
	// Expire the creator before the guest appears in the inventory.
	expired := make(chan error, 1)
	state.fg.BeforeCreate = func() {
		err := db.Model(&sandboxschema.Sandbox{}).Where("id = ?", row.ID).UpdateColumn("updated_at", time.Now().UTC().Add(-time.Hour)).Error
		if err == nil {
			peer.RecoverProjectSandboxes(ctx)
		}
		expired <- err
	}
	var guest string
	creator.conversationBridgeReady = func(_ context.Context, sb *gateway.Sandbox) error {
		guest = sb.ID
		state.fg.FailList = cause == "list"
		state.fg.FailDelete = cause != "list"
		if cause == "rejected" {
			return errors.New("bridge rejected guest")
		}
		return nil
	}
	creator.startProject(row, "")
	if err := <-expired; err != nil {
		t.Fatal(err)
	}
	state.fg.BeforeCreate = nil
	saved, err := peer.Get(row.ID)
	if err != nil || saved.StartState != sandboxstate.SandboxStartReleased || !state.fg.Has(guest) {
		t.Fatalf("late response failed to arrive after release: %v", err)
	}
	if c, err := peer.Capacity(); err != nil || c.Used != 1 {
		t.Fatalf("pending cleanup freed capacity: %+v %v", c, err)
	}
	if _, err := peer.ProjectSandbox(ctx, "alice", "second", nil); !errors.Is(err, sandboxapi.ErrCapacity) {
		t.Fatalf("unexpected admission while cleanup pending: %v", err)
	}
	state.fg.FailList, state.fg.FailDelete = false, false
	peer.ReconcileOnStartup(ctx)
	if c, err := peer.Capacity(); err != nil || c.Used != 0 || state.fg.Has(guest) {
		t.Fatalf("reconciliation left late guest behind: %+v %v", c, err)
	}
	replacement, err := peer.ProjectSandbox(ctx, "alice", "shop", nil)
	if err != nil || replacement.ID != row.ID || peer.WaitReady(ctx, replacement.ID, nil) != nil {
		t.Fatalf("retry failed: %v", err)
	}
	peer.RecoverProjectSandboxes(ctx)
	inventory := peer.Manager().ManagedInventory(ctx)
	if all, err := inventory.Guests, inventory.Err(); err != nil || len(all) != 1 || all[0].ID == guest {
		t.Fatalf("wrong guest remained after retry: %+v, %v", all, err)
	}
}

func TestLateAllocationRetryProtectsReplacementAndChecksCurrentIdentity(t *testing.T) {
	for _, cause := range []string{"unchanged", "different reservation", "different installation", "already gone"} {
		t.Run(cause, func(t *testing.T) { checkLateAllocationIdentity(t, cause) })
	}
}

func checkLateAllocationIdentity(t *testing.T, cause string) {
	db := newTestDB(t)
	state := &dockerState{}
	svc := newSandboxService(t, db, state)
	svc.SetMaxSandboxes(2)
	ctx := t.Context()
	current := sandboxrecord.Resident{Name: sandboxtest.LocalID("live"), ProjectID: "shop", ProjectOwner: "alice", Status: sandboxstate.SandboxStatusRunning}
	if err := svc.createSandboxRow(&current); err != nil {
		t.Fatal(err)
	}
	late := sandboxtest.LocalID("old")
	state.fg.Seed(current.Name)
	state.fg.Seed(late)
	state.fg.SetLabel(late, gateway.CorrelationNameKey(), "initial")
	state.fg.FailList = true
	svc.reclaimLateAllocation("initial", late)
	svc.reclaimLateAllocation("initial", late)
	if c, err := svc.Capacity(); err != nil || c.Used != 2 {
		t.Fatalf("wrong capacity after duplicate notice: %+v %v", c, err)
	}
	if rows, err := sandboxrecords.NewRecords(db).ListOwned(ctx, current.ProjectOwner); err != nil || len(rows) != 1 || rows[0].ID != current.ID {
		t.Fatalf("cleanup claim leaked to project inventory: %v", err)
	}
	switch cause {
	case "different reservation":
		state.fg.SetLabel(late, gateway.CorrelationNameKey(), "another")
	case "different installation":
		state.fg.SetLabel(late, "grasp.managed", "another")
	case "already gone":
		state.fg.SetStatus(late, "")
	}
	state.fg.FailList = false
	peer := newSandboxService(t, db, &dockerState{})
	peer.mgr = svc.mgr
	peer.RecoverProjectSandboxes(ctx)
	keep := cause == "different reservation" || cause == "different installation"
	if c, err := peer.Capacity(); err != nil || c.Used != 1 || !state.fg.Has(current.Name) || state.fg.Has(late) != keep {
		t.Fatalf("incorrect cleanup on retry: %+v %v", c, err)
	}
}
