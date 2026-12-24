package sandboxops

import (
	"context"
	"errors"
	"testing"

	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

type cleanupInventory struct {
	sandboxrecords.Records
	rows []sandboxrecord.Resident
}

func (i cleanupInventory) RunningOwnedIDs(_ context.Context, owner string) ([]uint, error) {
	var ids []uint
	for _, row := range i.rows {
		if row.ProjectOwner == owner {
			ids = append(ids, row.ID)
		}
	}
	return ids, nil
}

func (i cleanupInventory) Get(id uint) (*sandboxrecord.Resident, error) {
	for _, row := range i.rows {
		if row.ID == id {
			// Simulate a concurrent policy change after the initial list.
			row.ProjectID = "bound"
			row.KeepAlive = id == 4
			if id == 7 {
				row.ProjectOwner = "bob"
			}
			return &row, nil
		}
	}
	return nil, errors.New("unknown sandbox")
}

func TestCleanupCountsOnlyOwnedResidentsAndSeparatesFailures(t *testing.T) {
	sweeper := IdleSweeper{
		Records: cleanupInventory{rows: []sandboxrecord.Resident{
			{ID: 1, ProjectOwner: "bob"},
			{ID: 2, ProjectOwner: "alice"},
			{ID: 3, ProjectOwner: "alice"},
			{ID: 4, ProjectOwner: "alice"},
			{ID: 5, ProjectOwner: "alice"},
			{ID: 6, ProjectOwner: "alice"},
			{ID: 7, ProjectOwner: "alice"},
		}},
		ModelBusy:    func(r *sandboxrecord.Resident) bool { return r.ID == 2 },
		ExternalBusy: func(row *sandboxrecord.Resident) bool { return row.ID == 3 },
		LockResident: func(context.Context, uint) (func(), error) { return func() {}, nil },
		ReclaimLocked: func(_ context.Context, id uint, automatic bool) error {
			if id == 5 {
				return errors.New("save failed")
			}
			if id != 6 {
				t.Fatalf("unexpected stop of resident %d", id)
			}
			return nil
		},
	}
	want := sandboxapi.CleanupResult{Stopped: 1, Skipped: 4, Failed: 1}
	if got, err := sweeper.CleanupIdle(t.Context(), "alice"); err != nil || got != want {
		t.Fatalf("cleanup = %+v, %v, want %+v", got, err, want)
	}
}
