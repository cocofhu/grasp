package sandboxops

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

const sandboxSaveTimeout = 60 * time.Minute

// Reclaimer prepares and releases a workspace while Sandbox holds its resident lock.
type Reclaimer struct {
	Gateway func() *sandbox.Manager
	Keep    func() int
}

func (r Reclaimer) ReclaimLocked(ctx context.Context, target sandboxapi.ReclaimTarget, automatic bool) error {
	workspace, err := target.OpenWorkspace(ctx)
	if err != nil {
		return err
	}
	// Turns can also start inside the guest (shared or reattached sessions).
	// A failed probe keeps the original guest intact.
	busy, err := workspace.Activity(ctx)
	if err != nil {
		return fmt.Errorf("check guest activity: %w", err)
	}
	if busy {
		target.MarkActivity()
		return errors.New("sandbox still has a running model turn")
	}
	kind, err := r.Gateway().RecoveryKind(ctx, target.Release.Name)
	if err != nil {
		return err
	}
	if automatic && kind != models.SandboxRecoveryKindSnapshot {
		return errors.New("automatic reclaim only releases snapshot environments")
	}
	if kind == models.SandboxRecoveryKindFiles && !target.HasBackup() {
		return errors.New("workspace backup storage is unavailable")
	}
	owned, err := target.BeginSave(string(kind))
	if err != nil {
		return err
	}
	// The transition ends at RecordStopped. Retention then uses the
	// original caller's context and compares the committed point list.
	pruneCtx := ctx
	ctx, cancel := context.WithTimeout(owned, sandboxSaveTimeout)
	defer cancel()
	if err := CheckSoloActivity(ctx); err != nil {
		return err
	}
	if kind == models.SandboxRecoveryKindFiles {
		err = workspace.Save(ctx)
	}
	if err == nil {
		workspace.Archive(ctx)
		// A turn or keep-alive choice made during the save wins over release.
		err = workspace.Recheck(ctx, target.IdleSince, automatic)
	}
	if lost := CheckSoloActivity(ctx); lost != nil {
		return lost
	}
	if err == nil {
		// Record this attempt's verified release boundary before stopping the guest.
		err = target.MarkReleasing()
	}
	if err == nil {
		err = r.stop(ctx, target.Release.Name)
	}
	if lost := CheckSoloActivity(ctx); lost != nil {
		return lost
	}
	if err != nil {
		target.Release.RecordFailure(ctx, err)
		return err
	}
	target.Release.Teardown()
	if err := target.Release.RecordStopped(); err != nil {
		return err
	}
	target.NotifySolo(automatic)
	return target.Release.Prune(pruneCtx, r.Keep())
}

// FinishSavedReleaseLocked retries a durable release that may be halfway through
// deleting a provider workload. It finishes that Stop before freeing capacity.
func (r Reclaimer) FinishSavedReleaseLocked(ctx context.Context, release sandboxapi.ReclaimRelease, verify func(context.Context) error) error {
	if err := verify(ctx); err != nil {
		return err
	}
	err := r.stop(ctx, release.Name)
	if lost := CheckSoloActivity(ctx); lost != nil {
		return lost
	}
	if err != nil {
		release.RecordFailure(ctx, err)
		return err
	}
	if err := release.RecordStopped(); err != nil {
		return err
	}
	release.Teardown()
	return release.Prune(ctx, r.Keep())
}

func (r Reclaimer) stop(ctx context.Context, name string) error {
	// Verification may have blocked long enough for a peer to finish
	// this release and start a new workload with the same name.
	if err := CheckSoloActivity(ctx); err != nil {
		return err
	}
	// The gateway retains the specification and provider restore-point IDs.
	return r.Gateway().Stop(ctx, name, r.Keep())
}
