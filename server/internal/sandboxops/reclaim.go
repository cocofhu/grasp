package sandboxops

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/cocofhu/grasp/internal/gateway"
	"github.com/cocofhu/grasp/internal/models"
)

const sandboxSaveTimeout = 60 * time.Minute

// ReclaimWorkspace is the attached workspace used to prepare a release.
type ReclaimWorkspace struct {
	Activity  func(context.Context) (bool, error)
	Preflight func(context.Context) error
	Save      func(context.Context) error
	Archive   func(context.Context)
	Recheck   func(context.Context, time.Time) error
}

// ReclaimRelease owns the effects tied to an existing release attempt.
type ReclaimRelease struct {
	Name          string
	RecordFailure func(context.Context, error)
	RecordStopped func() error
	Teardown      func()
	Prune         func(context.Context, int) error
}

// ReclaimTarget describes the Sandbox state and workspace admitted for saving.
// The caller holds the per-resident lock for this operation.
type ReclaimTarget struct {
	Release       ReclaimRelease
	IdleSince     time.Time
	OpenWorkspace func(context.Context) (ReclaimWorkspace, error)
	MarkActivity  func()
	HasBackup     func() bool
	BeginSave     func(kind string) error
	MarkReleasing func() error
	NotifyPaused  func()
}

// Reclaimer prepares and releases a workspace while Sandbox holds its resident lock.
type Reclaimer struct {
	Gateway func() *gateway.Manager
	Keep    func() int
}

func (r Reclaimer) ReclaimLocked(ctx context.Context, target ReclaimTarget, automatic bool) error {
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
	// Reject an unrestorable checkout while the owner can still fix it.
	if err := workspace.Preflight(ctx); err != nil {
		return err
	}
	if err := target.BeginSave(string(kind)); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, sandboxSaveTimeout)
	defer cancel()
	if kind == models.SandboxRecoveryKindFiles {
		err = workspace.Save(ctx)
		// A terminal can switch branches during a long archive.
		if err == nil {
			err = workspace.Preflight(ctx)
		}
	}
	if err == nil {
		workspace.Archive(ctx)
		// A turn or keep-alive choice made during the save wins over release.
		err = workspace.Recheck(ctx, target.IdleSince)
	}
	if err == nil {
		// Record this attempt's verified release boundary before stopping the guest.
		err = target.MarkReleasing()
	}
	if err == nil {
		err = r.stop(ctx, target.Release.Name)
	}
	if err != nil {
		target.Release.RecordFailure(ctx, err)
		return err
	}
	target.Release.Teardown()
	if err := target.Release.RecordStopped(); err != nil {
		return err
	}
	target.NotifyPaused()
	return target.Release.Prune(ctx, r.Keep())
}

// FinishSavedReleaseLocked retries a durable release that may be halfway through
// deleting a provider workload. It finishes that Stop before freeing capacity.
func (r Reclaimer) FinishSavedReleaseLocked(ctx context.Context, release ReclaimRelease, verify func(context.Context) error) error {
	if err := verify(ctx); err != nil {
		return err
	}
	if err := r.stop(ctx, release.Name); err != nil {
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
	// The gateway retains the specification and provider restore-point IDs.
	return r.Gateway().Stop(ctx, name, r.Keep())
}
