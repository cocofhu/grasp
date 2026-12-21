package sandboxops

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// Resumer reconnects an existing workload or restores the latest saved point.
type Resumer struct {
	Gateway func() *sandbox.Manager
}

func (r Resumer) EnsureRunningLocked(ctx context.Context, target sandboxapi.ResumeTarget, prepare func() (sandbox.Spec, error)) (*sandbox.Sandbox, bool, error) {
	status, err := r.Gateway().ProbeStatus(ctx, target.Name)
	if lost := CheckSoloActivity(ctx); lost != nil {
		return nil, false, lost
	}
	if err != nil {
		return nil, false, err
	}
	wasRunning := target.RecordedRunning
	if target.InterruptedSave && status == string(models.SandboxObservationRunning) {
		// The interrupted save left the original guest running. Its workspace
		// may contain changes made after the archive was recorded.
		if err := target.RecoverOriginal(); err != nil {
			return nil, false, err
		}
		wasRunning = true
	}
	if wasRunning && status == string(models.SandboxObservationRunning) {
		sb, err := r.Gateway().AttachNoEnsure(ctx, target.Name)
		if err == nil {
			sb.Password = target.Password
			target.Touch()
		}
		return sb, true, err
	}
	// A provider pause can turn a read-only attach into a restore. Recheck
	// ownership before using a recovery point from before the probe.
	if target.ClaimRestore != nil {
		owned, release, err := target.ClaimRestore(ctx)
		if err != nil {
			return nil, false, err
		}
		defer release()
		ctx = owned
	}
	if status == string(models.SandboxObservationNotFound) {
		if _, saved := target.LatestPoint(); !target.SavedFiles || !saved {
			return nil, false, sandboxapi.ErrSoloSandboxGone
		}
		// A failed cold Create may leave a gateway record and files to restore.
		// ResumePrepared still needs the gateway record.
	}
	if target.Solo && (status == string(models.SandboxObservationStopped) || status == string(models.SandboxObservationExited)) {
		target.NotifyPaused()
	}
	sb, warm, err := r.resumeSavedOrStopped(ctx, target, status, prepare)
	if err != nil {
		// A slow verify or preparation can outlive the claim too. Do not
		// report its failure as the outcome of a replacement attempt.
		if lost := CheckSoloActivity(ctx); lost != nil {
			return nil, false, lost
		}
	}
	return sb, warm, err
}

func (r Resumer) resumeSavedOrStopped(ctx context.Context, target sandboxapi.ResumeTarget, status string, prepare func() (sandbox.Spec, error)) (*sandbox.Sandbox, bool, error) {
	files, snapshot := target.SavedFiles, target.SavedSnapshot
	if target.DetectRecovery {
		kind, err := r.Gateway().RecoveryKind(ctx, target.Name)
		if err != nil {
			return nil, false, err
		}
		files, snapshot = kind == models.SandboxRecoveryKindFiles, kind == models.SandboxRecoveryKindSnapshot
	}
	point, hasPoint := target.LatestPoint()
	if target.SavedFiles && !hasPoint {
		return nil, false, sandboxapi.ErrArchiveMissing
	}
	// A provider-paused snapshot goes straight through native resume.
	if files && hasPoint {
		if err := point.Verify(ctx); err != nil {
			return nil, false, err
		}
	}
	var prepared *sandbox.Spec
	if files && hasPoint && status != string(models.SandboxObservationRunning) {
		spec, err := prepare()
		if err != nil {
			return nil, false, fmt.Errorf("prepare saved sandbox configuration: %w", err)
		}
		prepared = &spec
		defer func() { _ = os.RemoveAll(spec.ConfigHome) }()
	}
	if err := CheckSoloActivity(ctx); err != nil {
		return nil, false, err
	}
	release, err := target.Reserve()
	if err != nil {
		return nil, false, err
	}
	keepReservation := true
	defer func() { release(keepReservation) }()
	// A capacity wait can outlast this attempt. A replacement owner or
	// the recovery sweep now decides whether the reservation is needed.
	if lost := CheckSoloActivity(ctx); lost != nil {
		return nil, false, lost
	}
	target.Teardown()
	// After the call starts, the guest may occupy capacity even if the reply
	// or the final record update fails.
	var sb *sandbox.Sandbox
	if status == string(models.SandboxObservationRunning) {
		sb, err = r.Gateway().AttachNoEnsure(ctx, target.Name)
	} else if prepared != nil {
		sb, err = r.Gateway().ResumePrepared(ctx, target.Name, *prepared)
	} else {
		sb, err = r.Gateway().Resume(ctx, target.Name)
	}
	if err == nil && files && hasPoint {
		err = point.Restore(ctx, func(ctx context.Context, archive io.Reader) error {
			return sb.RestoreWorkspaceChecked(ctx, archive, CheckSoloActivity)
		})
	}
	if lost := CheckSoloActivity(ctx); lost != nil {
		return nil, false, lost
	}
	if errors.Is(err, sandboxapi.ErrRestoreClaimLost) {
		return nil, false, err
	}
	if errors.Is(err, sandbox.ErrPausePending) {
		keepReservation = false // the provider is still saving, no resume admitted
		return nil, false, err
	}
	if err != nil {
		observed, probeErr := r.Gateway().ProbeStatus(ctx, target.Name)
		if lost := CheckSoloActivity(ctx); lost != nil {
			return nil, false, lost
		}
		stopped := probeErr == nil && (observed == string(models.SandboxObservationStopped) || observed == string(models.SandboxObservationExited))
		target.RecordFailure(err, stopped)
		return nil, false, err
	}
	sb.Password = target.Password
	if err := target.RecordRunning(sandboxapi.ResidentEndpoint{Host: sb.Host, ACPPort: sb.Port, CodeServerPort: sb.CodeServerPort}); err != nil {
		return nil, false, err
	}
	return sb, snapshot, nil
}
