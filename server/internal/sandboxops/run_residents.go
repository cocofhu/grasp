package sandboxops

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/run/sandboxrecovery"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	"github.com/cocofhu/grasp/internal/solo"
)

// RunResidents coordinates persisted Run sandbox retention and cleanup.
type RunResidents struct {
	Records *sandboxrecords.Records
	Runs    *sandboxrecovery.Reader
	Solo    *solo.Records

	MarkActivity func(uint)
	CancelTurn   func(uint)
	Destroy      func(context.Context, uint) error
}

// SetKeepAlive restarts the full idle interval when automatic reclaim is re-enabled.
func (r RunResidents) SetKeepAlive(runID string, on bool) error {
	if err := r.Runs.SetKeepAlive(runID, on); err != nil || on {
		return err
	}
	ids, err := r.Records.RunResidentIDs(runID)
	if err != nil {
		return err
	}
	for _, id := range ids {
		r.MarkActivity(id)
	}
	return nil
}

// KeepAlive reports whether the owner opts out of automatic reclaim.
// An unreadable owner record leaves the resident protected.
func (r RunResidents) KeepAlive(purpose models.SandboxPurpose, id uint, runID string) bool {
	var count int64
	var err error
	switch {
	case purpose == models.SandboxPurposeSolo:
		count, err = r.Solo.SandboxKeepAlive(id)
	case purpose == models.SandboxPurposeRun && runID != "":
		count, err = r.Runs.KeepAlive(runID)
	default:
		return false
	}
	return err != nil || count > 0
}

func (r RunResidents) Cancel(ctx context.Context, runID string) error {
	residents, err := r.Records.CancelRunResidents(ctx, runID)
	if err != nil {
		return err
	}
	for _, resident := range residents {
		r.CancelTurn(resident.ID)
	}
	// The FSM can finish before slow provider cleanup.
	go r.cleanupCancelled(residents)
	return nil
}

func (r RunResidents) cleanupCancelled(residents []sandboxapi.RunCleanupResident) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, resident := range residents {
		if ctx.Err() != nil {
			return
		}
		_ = r.Destroy(ctx, resident.ID)
	}
}
