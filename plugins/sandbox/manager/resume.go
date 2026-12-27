package sandboxops

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

// ServicesFor captures supported services without exporting controller-local addresses.
func ServicesFor(sb *gateway.Sandbox) sandboxapi.ResidentServices {
	return sandboxapi.ResidentServices{ACP: sb.Port > 0, IDE: sb.IDE != nil}
}

// ResumePoint represents the verified backup source for a workspace.
type ResumePoint struct {
	Key     string
	Verify  func(context.Context) error
	Restore func(context.Context, func(context.Context, io.Reader) error) error
}

// ResumeTarget uses the original record under the existing per-resident lock.
type ResumeTarget struct {
	Check           func(context.Context) error
	Missing         func(error)
	Validate        func(context.Context, *gateway.Sandbox) error
	Name, Password  string
	RecordedRunning bool
	InterruptedSave bool
	SavedFiles      bool
	SavedSnapshot   bool
	DetectRecovery  bool
	RecoverOriginal func() error
	Touch           func()
	NotifyPaused    func()
	LatestPoint     func() (ResumePoint, bool)
	Reserve         func() (release func(keep bool), err error)
	Teardown        func()
	RecordFailure   func(error, bool)
	RecordRunning   func(sandboxapi.ResidentServices) error
}

// Resumer reconnects an existing workload or restores the latest saved point.
type Resumer struct {
	Gateway func() *gateway.Manager
}

func (r Resumer) EnsureRunningLocked(ctx context.Context, target ResumeTarget, prepare func() (gateway.Spec, error)) (*gateway.Sandbox, bool, error) {
	status, err := r.Gateway().ProbeStatus(ctx, target.Name)
	if err != nil {
		return nil, false, err
	}
	wasRunning := target.RecordedRunning
	if target.InterruptedSave && status == string(sandboxstate.SandboxObservationRunning) {
		// The interrupted save left the original guest running. Its workspace
		// may contain changes made after the archive was recorded.
		if err := target.RecoverOriginal(); err != nil {
			return nil, false, err
		}
		wasRunning = true
	}
	if wasRunning && status == string(sandboxstate.SandboxObservationRunning) {
		sb, err := r.Gateway().AttachWithToken(ctx, target.Name, target.Password)
		if err == nil {
			target.Touch()
		}
		return sb, true, err
	}
	if status == string(sandboxstate.SandboxObservationNotFound) {
		if _, saved := target.LatestPoint(); !target.SavedFiles || !saved {
			if target.SavedSnapshot || target.SavedFiles {
				target.Missing(sandboxapi.ErrConversationSandboxGone)
			}
			return nil, false, sandboxapi.ErrConversationSandboxGone
		}
		// A failed cold Create may leave a gateway record and files to restore.
		// ResumePrepared still needs the gateway record.
	}
	return r.resumeSavedOrStopped(ctx, target, status, prepare)
}

// Only an absent archive and a confirmed inactive guest release a stranded
// reservation. A transient storage error or a live guest retains its slot.
func verifyResumeSource(ctx context.Context, target ResumeTarget, status string, point ResumePoint, files, hasPoint bool) error {
	var err error
	if target.SavedFiles && !hasPoint {
		err = fmt.Errorf("saved workspace recovery point is missing: %w", os.ErrNotExist)
	} else if files && hasPoint {
		err = point.Verify(ctx)
	}
	if errors.Is(err, os.ErrNotExist) && (status == string(sandboxstate.SandboxObservationStopped) || status == string(sandboxstate.SandboxObservationExited) || status == string(sandboxstate.SandboxObservationNotFound)) {
		target.Missing(err)
	}
	return err
}

type resumeSource struct {
	point        ResumePoint
	restoreFiles bool
	cold         bool
	snapshot     bool
}

func (r Resumer) resolveSource(ctx context.Context, target ResumeTarget, status string) (resumeSource, error) {
	files, snapshot := target.SavedFiles, target.SavedSnapshot
	if target.DetectRecovery {
		kind, err := r.Gateway().RecoveryKind(ctx, target.Name)
		if err != nil {
			return resumeSource{}, err
		}
		files, snapshot = kind == sandboxstate.SandboxRecoveryKindFiles, kind == sandboxstate.SandboxRecoveryKindSnapshot
	}
	point, hasPoint := target.LatestPoint()
	cold := false
	if files && hasPoint && status != string(sandboxstate.SandboxObservationRunning) {
		released, err := r.Gateway().WorkloadReleased(ctx, target.Name)
		if err != nil {
			return resumeSource{}, err
		}
		cold = released
		// A resumed workspace can have newer edits than its last archive.
		// An interrupted restore still needs its verification and receipt.
		if !released && target.RecordedRunning {
			files = false
		}
	}
	if err := verifyResumeSource(ctx, target, status, point, files, hasPoint); err != nil {
		return resumeSource{}, err
	}
	return resumeSource{point: point, restoreFiles: files && hasPoint, cold: cold, snapshot: snapshot}, nil
}

func (r Resumer) resumeSavedOrStopped(ctx context.Context, target ResumeTarget, status string, prepare func() (gateway.Spec, error)) (*gateway.Sandbox, bool, error) {
	source, err := r.resolveSource(ctx, target, status)
	if err != nil {
		return nil, false, err
	}
	var prepared *gateway.Spec
	if source.cold {
		spec, err := prepare()
		if err != nil {
			return nil, false, fmt.Errorf("prepare saved sandbox configuration: %w", err)
		}
		prepared = &spec
	}
	release, err := target.Reserve()
	if err != nil {
		return nil, false, err
	}
	keepReservation := false
	defer func() { release(keepReservation) }()
	if err := target.Check(ctx); err != nil {
		return nil, false, err
	}
	if status == string(sandboxstate.SandboxObservationStopped) || status == string(sandboxstate.SandboxObservationExited) {
		target.NotifyPaused()
	}
	target.Teardown()
	if err := target.Check(ctx); err != nil {
		return nil, false, err
	}
	// After the call starts, the guest may occupy capacity even if the reply
	// or the final record update fails.
	keepReservation = true
	var sb *gateway.Sandbox
	if status == string(sandboxstate.SandboxObservationRunning) {
		sb, err = r.Gateway().AttachWithToken(ctx, target.Name, target.Password)
	} else if prepared != nil {
		sb, err = r.Gateway().ResumePreparedChecked(ctx, target.Name, *prepared, target.Check)
	} else {
		sb, err = r.Gateway().ResumeChecked(ctx, target.Name, target.Check)
	}
	if checkErr := target.Check(ctx); checkErr != nil {
		return nil, false, checkErr
	}
	if err == nil {
		sb.Password = target.Password
	}
	if err == nil && sb.RestoringWorkspace() && !source.restoreFiles && !source.snapshot {
		err = errors.New("new workspace requires a verified recovery point")
	}
	if err == nil && source.restoreFiles {
		err = source.point.Restore(ctx, func(ctx context.Context, archive io.Reader) error {
			return sb.RestoreWorkspaceChecked(ctx, source.point.Key, archive, target.Check)
		})
	}
	if err == nil && target.Validate != nil {
		err = target.Validate(ctx, sb)
	}
	if err == nil && sb.RestoringWorkspace() {
		err = errors.New("workspace verification did not complete")
	}
	if checkErr := target.Check(ctx); checkErr != nil {
		return nil, false, checkErr
	}
	if errors.Is(err, gateway.ErrPausePending) {
		keepReservation = false // the provider is still saving, no resume admitted
		return nil, false, err
	}
	if err != nil {
		observed, probeErr := r.Gateway().ProbeStatus(ctx, target.Name)
		stopped := probeErr == nil && (observed == string(sandboxstate.SandboxObservationStopped) || observed == string(sandboxstate.SandboxObservationExited) || observed == string(sandboxstate.SandboxObservationNotFound))
		target.RecordFailure(err, stopped)
		return nil, false, err
	}
	if err := target.RecordRunning(ServicesFor(sb)); err != nil {
		return nil, false, err
	}
	return sb, source.snapshot, nil
}
