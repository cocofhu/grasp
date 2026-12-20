package soloflow

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/sandboxgw"
)

// SessionTarget is the owned record used by a Solo lifecycle operation.
type SessionTarget struct {
	Status    models.SoloStatus
	SandboxID uint
}

// StopSteps keep the stop transition with the existing record and worker.
type StopSteps struct {
	SandboxAvailable bool
	Busy             func() bool
	MarkStopping     func() (bool, error)
	Publish          func()
	Finish           func()
}

// StopSession starts the existing asynchronous workspace stop.
func StopSession(target SessionTarget, steps StopSteps) error {
	switch target.Status {
	case models.SoloStatusStopped, models.SoloStatusStopping:
		return nil
	case models.SoloStatusRunning:
	default:
		return sessionNotRunning()
	}
	if !steps.SandboxAvailable || target.SandboxID == 0 {
		return apperr.New(http.StatusServiceUnavailable, apperr.BackupUnavailable, "workspace backup is unavailable", nil)
	}
	if steps.Busy() {
		return apperr.New(http.StatusConflict, apperr.SessionBusy, "session is replying; stop it after the reply finishes", nil)
	}
	marked, err := steps.MarkStopping()
	if err != nil {
		return err
	}
	if !marked {
		return sessionNotRunning()
	}
	steps.Publish()
	go steps.Finish()
	return nil
}

// ResumeSteps provide the pending transition and the existing background restore.
type ResumeSteps struct {
	ServicesAvailable bool
	CheckAgent        func() error
	MarkStarting      func(time.Time) (bool, error)
	Publish           func()
	Finish            func()
}

// ResumeSession starts recovery from the last successful point.
func ResumeSession(status models.SoloStatus, steps ResumeSteps) error {
	if status != models.SoloStatusStopped {
		return sessionNotStopped()
	}
	if !steps.ServicesAvailable {
		return errors.New("solo unavailable")
	}
	if err := steps.CheckAgent(); err != nil {
		return err
	}
	marked, err := steps.MarkStarting(time.Now())
	if err != nil {
		return err
	}
	if !marked {
		return sessionNotStopped()
	}
	steps.Publish()
	go steps.Finish()
	return nil
}

// WakeSession resumes the same resident, retaining its original recovery errors.
func WakeSession(ctx context.Context, target SessionTarget, wake func(context.Context, uint) error, failureText func(error) string) error {
	if target.Status != models.SoloStatusRunning || target.SandboxID == 0 {
		return sessionNotRunning()
	}
	if wake == nil {
		return errors.New("solo unavailable")
	}
	if err := wake(ctx, target.SandboxID); err != nil {
		if errors.Is(err, sandboxgw.ErrPausePending) {
			return apperr.Wrap(err, http.StatusServiceUnavailable, apperr.PausePending, "sandbox is saving a snapshot; retry shortly", nil)
		}
		var coded *apperr.Error
		if errors.As(err, &coded) {
			return err
		}
		reason := failureText(err)
		return apperr.Wrap(err, http.StatusBadGateway, apperr.WakeFailed, "environment wake failed: "+reason,
			map[string]any{"reason": reason})
	}
	return nil
}

// CloseSteps update the owned session and clean up its original resident.
type CloseSteps struct {
	MarkClosed      func(time.Time) error
	CancelQueue     func()
	ClearDeferred   func()
	Destroy         func(context.Context, uint) error
	CleanupAccepted func(uint) bool
	RecordFailure   func(error)
	AppendNotice    func(prompts.Key)
	Publish         func()
}

// CloseSession settles the queue and releases the resident before publishing.
func CloseSession(ctx context.Context, target SessionTarget, steps CloseSteps) error {
	closing := target.Status != models.SoloStatusClosed
	if closing {
		if err := steps.MarkClosed(time.Now()); err != nil {
			return err
		}
		steps.CancelQueue()
		steps.ClearDeferred()
	}
	// A previous attempt may have closed the session without recording
	// the sandbox cleanup intent. Retry only the idempotent release.
	err := steps.Destroy(ctx, target.SandboxID)
	if closing {
		if err != nil {
			steps.RecordFailure(err)
			steps.AppendNotice(prompts.StatusCloseCleaning)
		} else {
			steps.AppendNotice(prompts.StatusClosedReleased)
		}
		steps.Publish()
	}
	if err != nil && steps.CleanupAccepted(target.SandboxID) {
		return nil
	}
	return err
}

// RestartSteps update the retained session before opening a new resident.
type RestartSteps struct {
	CheckAgent    func() error
	Destroy       func(context.Context, uint) error
	HasDialogue   func() bool
	RecordRestart func(time.Time, bool) error
	Open          func(context.Context) error
	RecordFailure func(error)
	OpenError     func(error) error
	AppendNotice  func()
	Publish       func()
}

// RestartSession recreates a resident for an inactive session.
func RestartSession(ctx context.Context, target SessionTarget, steps RestartSteps) error {
	if target.Status == models.SoloStatusStarting || target.Status == models.SoloStatusRunning || target.Status == models.SoloStatusStopping {
		return apperr.New(http.StatusConflict, apperr.SessionActive, "session is still running", nil)
	}
	if err := steps.CheckAgent(); err != nil {
		return err
	}
	if err := steps.Destroy(ctx, target.SandboxID); err != nil {
		return err
	}
	hasDialogue := steps.HasDialogue()
	if err := steps.RecordRestart(time.Now(), hasDialogue); err != nil {
		return err
	}
	if err := steps.Open(ctx); err != nil {
		steps.RecordFailure(err)
		steps.Publish()
		return steps.OpenError(err)
	}
	steps.AppendNotice()
	steps.Publish()
	return nil
}

func sessionNotRunning() error {
	return apperr.New(http.StatusConflict, apperr.SessionNotRunning, "session is not running", nil)
}

func sessionNotStopped() error {
	return apperr.New(http.StatusConflict, apperr.SessionNotStopped, "session is not stopped", nil)
}
