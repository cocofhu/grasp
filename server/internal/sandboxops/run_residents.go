package sandboxops

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/run/sandboxrecovery"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	"github.com/cocofhu/grasp/internal/solo"
	"github.com/rs/zerolog/log"
)

// RunResidents coordinates persisted Run sandbox registration, retention and cleanup.
type RunResidents struct {
	Records *sandboxrecords.Records
	Runs    *sandboxrecovery.Reader
	Solo    *solo.Records

	Admit        func(func(context.Context) error) error
	Activate     func(current, replaced string)
	Deactivate   func(string)
	MarkActivity func(uint)
	CancelTurn   func(uint)
	Destroy      func(context.Context, uint) error
}

// Begin records admission before the gateway provisions a per-node sandbox.
func (r RunResidents) Begin(info sandboxapi.RunRegistration) error {
	if info.Name == "" {
		return nil
	}
	now := time.Now()
	if err := r.Admit(func(ctx context.Context) error { return r.Records.CreateRunPlaceholder(ctx, info, now) }); err != nil {
		return err
	}
	r.Activate(info.Name, "")
	return nil
}

// Register activates the gateway sandbox, adopting the saved placeholder in place.
func (r RunResidents) Register(info sandboxapi.RunRegistration) {
	if info.Name == "" {
		return
	}
	updatedAt, activeAt, modelActiveAt := time.Now(), time.Now(), time.Now()
	r.Runs.MarkVisitReady(info.RunID, info.NodeID, updatedAt)
	replaced, adopted, err := r.Records.RegisterRunningRun(info, updatedAt, activeAt, modelActiveAt)
	if err != nil {
		message := "register run sandbox failed"
		if adopted {
			message = "adopt run sandbox failed"
		}
		log.Warn().Err(err).Str("name", info.Name).Msg(message)
	}
	r.Activate(info.Name, replaced)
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
		r.Deactivate(resident.Name)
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
