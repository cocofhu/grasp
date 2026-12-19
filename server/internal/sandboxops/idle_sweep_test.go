package sandboxops

import (
	"context"
	"errors"
	"testing"

	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/api/record"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox/api/storage"
)

type cleanupInventory struct {
	sandboxrecords.Records
	rows []sandboxrecord.Resident
}

func (i cleanupInventory) RunningResidents() ([]sandboxrecord.Resident, error) {
	return i.rows, nil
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
		}},
		ModelBusy:    func(r *sandboxrecord.Resident) bool { return r.ID == 2 },
		ExternalBusy: func(id uint) bool { return id == 3 },
		KeepAlive:    func(r *sandboxrecord.Resident) bool { return r.ID == 4 },
		Reclaim: func(_ context.Context, id uint) error {
			if id == 5 {
				return errors.New("save failed")
			}
			if id != 6 {
				t.Fatalf("unexpected stop of resident %d", id)
			}
			return nil
		},
	}
	want := sandboxapi.CleanupResult{Stopped: 1, Skipped: 3, Failed: 1}
	if got, err := sweeper.CleanupIdle(t.Context(), "alice"); err != nil || got != want {
		t.Fatalf("cleanup = %+v, %v, want %+v", got, err, want)
	}
}
