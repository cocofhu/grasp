package sandboxops

import (
	"context"
	"net/http"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxmsg "github.com/cocofhu/grasp/plugins/sandbox/messages"
)

// Removal describes the Sandbox record and its operations during one deletion.
type Removal struct {
	Name             string
	Busy             func() bool
	ArchiveWorkspace func(context.Context)
	BeginCleanup     func() error
	CloseAndArchive  func(context.Context)
	MarkReleased     func() error
	Prune            func(context.Context) error
	CleanupFailure   func(error, bool) error
	NotifySessions   func()
	Delete           func() error
	Complete         func()
}

// Remover coordinates releasing the workload and removing its Sandbox record.
type Remover struct {
	LockResident     func(context.Context, uint) (context.Context, string, func(), error)
	Load             func(uint, string) (Removal, error)
	Gateway          func() *gateway.Manager
	WorkloadReleased func(string) bool
}

func (r Remover) Remove(ctx context.Context, id uint) error {
	ctx, owner, unlock, err := r.LockResident(ctx, id)
	if err != nil {
		return err
	}
	defer unlock()
	target, err := r.Load(id, owner)
	if err != nil {
		return err
	}
	if target.Busy() {
		return apperr.APIError(http.StatusConflict, sandboxmsg.ErrorsSandboxDestroyBusy, nil)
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
	defer target.NotifySessions()
	if err := target.Delete(); err != nil {
		return err
	}
	target.Complete()
	return nil
}
