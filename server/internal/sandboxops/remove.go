package sandboxops

import (
	"context"
	"net/http"
	"os"

	"github.com/cocofhu/grasp/internal/prompts"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// Remover coordinates releasing the workload and removing its Sandbox record.
type Remover struct {
	LockResident     func(context.Context, uint) (func(), error)
	Load             func(context.Context, uint) (sandboxapi.Removal, error)
	Gateway          func() *sandbox.Manager
	WorkloadReleased func(string) bool
}

func (r Remover) Remove(ctx context.Context, id uint) error {
	unlock, err := r.LockResident(ctx, id)
	if err != nil {
		return err
	}
	defer unlock()
	target, err := r.Load(ctx, id)
	if err != nil {
		return err
	}
	if target.Busy() {
		return prompts.APIError(http.StatusConflict, prompts.ErrorsSandboxDestroyBusy, nil)
	}
	target.ArchiveWorkspace(ctx)
	if err := target.BeginCleanup(); err != nil {
		return err
	}
	target.CloseAndArchive(ctx)
	if err := r.Gateway().DestroyByName(ctx, target.Name); err != nil {
		status, probeErr := r.Gateway().ProbeStatus(ctx, target.Name)
		released := probeErr == nil && r.WorkloadReleased(status)
		return target.CleanupFailure(err, released)
	}
	// The provider accepted deletion. Keep a retry row if file cleanup fails
	// after the workload has released its compute slot.
	if err := target.MarkReleased(); err != nil {
		return err
	}
	if err := target.Prune(ctx); err != nil {
		return target.CleanupFailure(err, true)
	}
	if target.HomeDir != "" {
		if err := os.RemoveAll(target.HomeDir); err != nil {
			return target.CleanupFailure(err, true)
		}
	}
	if target.Solo {
		defer target.NotifySolo()
	}
	if err := target.Delete(); err != nil {
		return err
	}
	target.Complete()
	return nil
}
