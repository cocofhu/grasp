package session

import (
	"context"
	"errors"
	"time"

	"github.com/cocofhu/grasp/internal/sandboxops"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	soloapi "github.com/cocofhu/grasp/internal/solo/api"
	"github.com/cocofhu/grasp/internal/soloflow"
)

func soloLifecycleTarget(row *models.SoloSession) soloflow.SessionTarget {
	return soloflow.SessionTarget{Status: row.Status, SandboxID: row.SandboxID}
}

func (s *SoloService) checkLifecycleAgent(name string) error {
	if _, ok := s.agents.Get(name); !ok {
		return agentNotFound(name)
	}
	return nil
}

// Stop starts archiving the session and returns its persisted stopping view.
func (s *SoloService) Stop(ctx context.Context, id, user string) (*SoloSessionView, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return nil, err
	}
	snapshot := *row
	err = soloflow.StopSession(soloLifecycleTarget(row), soloflow.StopSteps{
		SandboxAvailable: s.sbx != nil,
		Busy: func() bool {
			if c := s.lookup(id); c != nil {
				sn := c.sess.Snapshot()
				return sn.Busy || sn.Waiting > 0
			}
			return false
		},
		MarkStopping: func() (bool, error) { return s.MarkSoloStopping(row) },
		Publish:      func() { s.publishStatus(id) },
		Finish:       func() { s.finishStop(snapshot) },
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, id, user)
}

// Resume starts restoring the latest successful recovery point.
func (s *SoloService) Resume(ctx context.Context, id, user string) (*SoloSessionView, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return nil, err
	}
	snapshot := *row
	var worker context.Context
	var release func()
	err = soloflow.ResumeSession(row.Status, soloflow.ResumeSteps{
		ServicesAvailable: s.sbx != nil && s.agents != nil,
		CheckAgent:        func() error { return s.checkLifecycleAgent(row.AgentName) },
		MarkStarting: func(now time.Time) (bool, error) {
			worker, release, err = sandboxops.SoloResume(s.db, snapshot.SandboxID).TrackWorker(ctx)
			if err != nil {
				return false, err
			}
			marked, err := s.MarkSoloStarting(&snapshot, now)
			if err != nil || !marked {
				release()
			}
			return marked, err
		},
		Publish: func() { s.publishStatus(id) },
		Finish: func() {
			defer release()
			s.finishResume(worker, snapshot)
		},
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, id, user)
}

// Wake resumes the current resident with the same recovery lock as a running turn.
func (s *SoloService) Wake(ctx context.Context, id, user string) (*SoloSessionView, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return nil, err
	}
	var wake func(context.Context, uint) error
	if s.sbx != nil {
		wake = s.sbx.EnsureSoloRunning
	}
	err = soloflow.WakeSession(ctx, soloLifecycleTarget(row), wake, func(err error) string { return prompts.StoredFailureText(lang.EN, err) })
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, id, user)
}

// Close stops turns, destroys the sandbox and keeps the history read-only.
func (s *SoloService) Close(ctx context.Context, id, user string) (*SoloSessionView, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return nil, err
	}
	err = soloflow.CloseSession(ctx, soloLifecycleTarget(row), soloflow.CloseSteps{
		MarkClosed: func(now time.Time) error { return s.MarkSoloClosed(ctx, row, now) },
		CancelQueue: func() {
			if c := s.lookup(id); c != nil {
				c.sess.Cancel(true)
			}
		},
		ClearDeferred: func() { s.clearDeferredQueue(id) },
		Destroy:       s.destroySandbox,
		CleanupAccepted: func(sandboxID uint) bool {
			resident, err := s.residentRecords.Get(sandboxID)
			// A busy resident can still occupy the last slot after the intent
			// was saved. Keep workflow cleanup active until compute is free.
			return err == nil && resident.CleanupPending && (row.RunID == nil || resident.Status == models.SandboxStatusStopped)
		},
		RecordFailure: func(err error) {
			s.SaveSoloCloseError(row, prompts.StoredFailureText(row.Language(), prompts.NewError(prompts.StatusCloseCleanupPending, prompts.Args{"Detail": err})))
		},
		AppendNotice: func(key prompts.Key) { s.AppendSystem(id, key, nil) },
		Publish:      func() { s.publishStatus(id) },
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, id, user)
}

// releaseInactive requires cancellation to claim a stopped workspace before
// setting cleanup_pending. A resumed workspace must never receive that flag.
func (s *SoloService) releaseInactive(ctx context.Context, row *models.SoloSession) error {
	if row.Status != models.SoloStatusStopped || row.SandboxID == 0 || s.sbx == nil {
		return s.destroySandbox(ctx, row.SandboxID)
	}
	ctx = soloapi.WithStoppedRelease(ctx, soloapi.StoppedRelease{
		SessionID: row.ID, UserID: row.UserID, SandboxID: row.SandboxID, Restarts: row.Restarts,
		LastActiveAt: row.LastActiveAt,
	})
	if err := s.destroySandbox(ctx, row.SandboxID); err != nil {
		return err
	}
	row.Status = models.SoloStatusClosed
	return nil
}

// Restart opens a fresh resident and retains the conversation for its next turn.
func (s *SoloService) Restart(ctx context.Context, id, user string) (*SoloSessionView, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return nil, err
	}
	if row.Status == models.SoloStatusStarting && row.SandboxID == 0 &&
		s.retryRestartFailure(restartAttempt{row.ID, row.UserID, row.Restarts}) {
		row.Status = models.SoloStatusError
	}
	var release func()
	defer func() {
		if release != nil {
			release()
		}
	}()
	err = soloflow.RestartSession(ctx, soloLifecycleTarget(row), soloflow.RestartSteps{
		CheckAgent:  func() error { return s.checkLifecycleAgent(row.AgentName) },
		Destroy:     func(ctx context.Context) error { return s.releaseInactive(ctx, row) },
		HasDialogue: func() bool { return s.HasDialogue(id) },
		RecordRestart: func(now time.Time, hasDialogue bool) error {
			// Register before exposing an unbound restart to other processes.
			release, err = sandboxops.SoloRestart(s.db, id, row.Restarts+1).Track(ctx)
			if err != nil {
				return err
			}
			if err := s.SaveSoloRestart(ctx, row, hasDialogue, now); err != nil {
				return err
			}
			row.Restarts++
			row.SandboxID, row.Status = 0, models.SoloStatusStarting
			return nil
		},
		Open:          func(ctx context.Context) error { return s.openSandbox(ctx, row) },
		RecordFailure: func(err error) { s.recordRestartFailure(row, prompts.StoredFailureText(row.Language(), err)) },
		OpenError: func(err error) error {
			var limit sandboxops.ErrSandboxLimit
			if errors.As(err, &limit) {
				return sandboxLimit(limit)
			}
			return err
		},
		AppendNotice: func() { s.AppendSystem(id, prompts.StatusRestarted, nil) },
		Publish:      func() { s.publishStatus(id) },
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, id, user)
}
