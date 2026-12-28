package sandboxops

import (
	"context"
	"errors"
	"time"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

const sandboxSaveTimeout = 60 * time.Minute

// ReclaimWorkspace is the attached workspace used to prepare a release.
type ReclaimWorkspace struct {
	CheckActivity func(context.Context, sandboxstate.SandboxRecoveryKind) error
	Preflight     func(context.Context) error
	Save          func(context.Context) error
	Archive       func(context.Context)
	Recheck       func(context.Context, time.Time) error
}

// ReclaimRelease owns the effects tied to an existing release attempt.
type ReclaimRelease struct {
	Name          string
	Stop          func(context.Context, int) error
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
	RecheckPaused func(context.Context, time.Time) error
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
	kind, err := r.Gateway().RecoveryKind(ctx, target.Release.Name)
	if err != nil {
		return err
	}
	// A provider may already have suspended a snapshot guest. Its release
	// still needs a durable intent, but there is no live workspace to attach.
	if kind == sandboxstate.SandboxRecoveryKindSnapshot {
		status, err := r.Gateway().ProbeStatus(ctx, target.Release.Name)
		if err != nil {
			return err
		}
		if status == string(sandboxstate.SandboxObservationStopped) || status == string(sandboxstate.SandboxObservationExited) {
			return r.saveAndRelease(ctx, target, kind, target.RecheckPaused)
		}
		if status != string(sandboxstate.SandboxObservationRunning) {
			return errors.New("cannot confirm snapshot guest status before reclaim")
		}
	}
	workspace, err := target.OpenWorkspace(ctx)
	if err != nil {
		return err
	}
	if err := workspace.CheckActivity(ctx, kind); err != nil {
		return err
	}
	if automatic && kind != sandboxstate.SandboxRecoveryKindSnapshot {
		return errors.New("automatic reclaim only releases snapshot environments")
	}
	if kind == sandboxstate.SandboxRecoveryKindFiles && !target.HasBackup() {
		return errors.New("workspace backup storage is unavailable")
	}
	// Reject an unrestorable checkout while the owner can still fix it.
	if err := workspace.Preflight(ctx); err != nil {
		return err
	}
	return r.saveAndRelease(ctx, target, kind, func(ctx context.Context, idleSince time.Time) error {
		// Include any Git objects written while capturing the last diff.
		workspace.Archive(ctx)
		if kind == sandboxstate.SandboxRecoveryKindFiles {
			if err := workspace.Save(ctx); err != nil {
				return err
			}
			// A terminal can switch branches during a long archive.
			if err := workspace.Preflight(ctx); err != nil {
				return err
			}
		}
		return workspace.Recheck(ctx, idleSince)
	})
}

func (r Reclaimer) saveAndRelease(ctx context.Context, target ReclaimTarget, kind sandboxstate.SandboxRecoveryKind, prepare func(context.Context, time.Time) error) error {
	if err := target.BeginSave(string(kind)); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, sandboxSaveTimeout)
	defer cancel()
	err := prepare(ctx, target.IdleSince)
	if err == nil {
		// Record this attempt's verified release boundary before stopping the guest.
		err = target.MarkReleasing()
	}
	if err == nil {
		err = target.Release.Stop(ctx, r.Keep())
	}
	if err != nil {
		target.Release.RecordFailure(ctx, err)
		return err
	}
	if err := target.Release.RecordStopped(); err != nil {
		return err
	}
	target.Release.Teardown()
	target.NotifyPaused()
	return target.Release.Prune(ctx, r.Keep())
}

// FinishSavedReleaseLocked retries a durable release that may be halfway through
// deleting a provider workload. It finishes that Stop before freeing capacity.
func (r Reclaimer) FinishSavedReleaseLocked(ctx context.Context, release ReclaimRelease) error {
	if err := release.Stop(ctx, r.Keep()); err != nil {
		release.RecordFailure(ctx, err)
		return err
	}
	if err := release.RecordStopped(); err != nil {
		return err
	}
	release.Teardown()
	return release.Prune(ctx, r.Keep())
}
