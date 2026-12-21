package resident

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/gateway"
	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/api/record"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox/api/storage"
)

func TestStartupPreservesInFlightProjectAllocation(t *testing.T) {
	for _, retry := range []bool{false, true} {
		name := "first"
		if retry {
			name = "retry"
		}
		t.Run(name, func(t *testing.T) { checkInFlightAllocation(t, retry) })
	}
}

func checkInFlightAllocation(t *testing.T, retry bool) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	db := newTestDB(t)
	ds := &dockerState{}
	creator := newSandboxService(t, db, ds)
	other := newSandboxService(t, db, &dockerState{})
	other.mgr = creator.mgr
	other.SetMaxSandboxes(1)
	creator.SetMaxSandboxes(1)
	if retry {
		row := sandboxrecord.Resident{Name: "failed", ProjectOwner: "alice", ProjectID: new("shop"), Status: models.SandboxStatusError, StartState: models.SandboxStartReleased}
		if err := creator.createSandboxRow(&row); err != nil {
			t.Fatal(err)
		}
	}
	entered, proceed := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(proceed) })
	defer release()
	ds.fg.BeforeCreate = sync.OnceFunc(func() { close(entered); <-proceed })
	row, err := creator.ProjectSandbox(ctx, "alice", "shop", nil)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	other.ReconcileOnStartup(ctx)
	other.RecoverProjectSandboxes(ctx)
	if cap, err := other.Capacity(); err != nil || cap.Used != 1 {
		t.Errorf("released active creator: %+v %v", cap, err)
	}
	release()
	if err := creator.WaitReady(ctx, row.ID, nil); err != nil {
		t.Fatal(err)
	}
	same, err := other.ProjectSandbox(ctx, "alice", "shop", nil)
	if err != nil || same.ID != row.ID || same.Token != row.Token || same.Status != models.SandboxStatusRunning {
		t.Fatalf("replaced allocation: %+v %v", same, err)
	}
	if _, err = other.ProjectSandbox(ctx, "bob", "other", nil); !errors.Is(err, sandboxapi.ErrCapacity) {
		t.Fatalf("quota reused: %v", err)
	}
	other.ReconcileOnStartup(ctx)
	if guests, err := other.Manager().ListManaged(ctx); err != nil || len(guests) != 1 || guests[0].ID != same.Name {
		t.Fatalf("allocation no longer unique: %v %v", guests, err)
	}
}

func TestLateAllocationChecksGatewayOwnership(t *testing.T) {
	for _, adopted := range []bool{false, true} {
		name := "unclaimed"
		if adopted {
			name = "adopted"
		}
		t.Run(name, func(t *testing.T) {
			db := newTestDB(t)
			svc := newSandboxService(t, db, &dockerState{})
			row := sandboxrecord.Resident{Name: "late", ProjectID: new("shop"), ProjectOwner: "alice", Status: models.SandboxStatusCreating, Token: "first"}
			if err := svc.createSandboxRow(&row); err != nil {
				t.Fatal(err)
			}
			records := sandboxrecords.NewRecords(db)
			var id string
			svc.conversationBridgeReady = func(ctx context.Context, sb *gateway.Sandbox) error {
				id = sb.ID
				if adopted {
					changed, err := records.CompleteStart(row.ID, row.Name, sb.ID, sandboxapi.ResidentServices{ACP: sb.Port > 0}, "", time.Now())
					if err != nil || !changed {
						t.Fatalf("adoption: %v %v", changed, err)
					}
				} else {
					changed, err := records.FailStart(row.ID, row.Name, "expired", true)
					if err != nil || !changed {
						t.Fatalf("release: %v %v", changed, err)
					}
				}
				return nil
			}
			svc.startProject(row)
			guests, err := svc.Manager().ListManaged(t.Context())
			if err != nil || id == "" || (adopted && (len(guests) != 1 || guests[0].ID != id)) || (!adopted && len(guests) != 0) {
				t.Fatalf("late create %q, adopted=%v, guests=%v, err=%v", id, adopted, guests, err)
			}
		})
	}
}

func TestExpiredProjectAllocationReturnsToReconciliation(t *testing.T) {
	db := newTestDB(t)
	svc := newSandboxService(t, db, &dockerState{})
	records := sandboxrecords.NewRecords(db)
	old := time.Now().Add(-time.Hour)
	row := sandboxrecord.Resident{Name: "abandoned", ProjectOwner: "alice", ProjectID: new("shop"), Status: models.SandboxStatusCreating, StartState: models.SandboxStartAllocating, UpdatedAt: old}
	if err := svc.createSandboxRow(&row); err != nil {
		t.Fatal(err)
	}
	live := sandboxrecord.Resident{Name: "live", ProjectOwner: "alice", ProjectID: new("live"), Status: models.SandboxStatusCreating, StartState: models.SandboxStartAllocating, UpdatedAt: old}
	if err := svc.createSandboxRow(&live); err != nil {
		t.Fatal(err)
	}
	if err := records.RenewStartLease(t.Context(), live.ID, live.Name); err != nil {
		t.Fatal(err)
	}
	if err := records.RenewStartLease(t.Context(), row.ID, "stale"); err != nil {
		t.Fatal(err)
	}
	svc.RecoverProjectSandboxes(t.Context())
	if got, err := svc.Get(row.ID); err != nil || got.StartState != models.SandboxStartReleased {
		t.Fatalf("expired reservation: %+v %v", got, err)
	}
	if got, err := svc.Get(live.ID); err != nil || got.StartState != models.SandboxStartAllocating {
		t.Fatalf("renewed reservation: %+v %v", got, err)
	}
}
