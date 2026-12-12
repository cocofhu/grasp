package session

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/soloflow"
)

func (s *SoloService) openSandbox(ctx context.Context, row *models.SoloSession) error {
	sid := row.ID
	model := chatModelID(row)
	runID := ""
	if row.RunID != nil {
		runID = *row.RunID
	}
	sb, err := s.sbx.OpenSoloSandbox(ctx, soloflow.SoloSandboxOptions{
		Profile: row.AgentName, SessionID: sid, Repos: row.Repos, InitialModelID: model,
		RunID: runID, Restart: row.Restarts,
		Language:               row.Language(),
		InitialConfigurationID: chatConfigurationID(row),
		ReasoningEffort:        row.CurrentReasoningEffort,
		ServiceTier:            row.CurrentServiceTier,
		OnEnv: func(sources map[string]string) {
			s.SaveOpeningEnvironment(sid, sources)
		},
		OnReady: func(sandboxID uint) {
			if s.MarkResidentReady(sid, sandboxID) {
				s.publishStatus(sid)
			}
		},
		OnFail: func(sandboxID uint, err error) {
			if s.MarkResidentStartFailed(sid, sandboxID, prompts.StoredFailureText(row.Language(), err)) {
				s.publishStatus(sid)
			}
		},
	})
	if err != nil {
		return err
	}
	row.SandboxID = sb.ID
	if runID != "" {
		bound, err := s.BindWorkflowResident(ctx, sid, sb.ID, row.Status)
		if err != nil || !bound {
			return err
		}
		// A concurrent opener or a restarted process may have reused an
		// already-running reservation without receiving its ready callback.
		if current, err := s.sbx.Get(sb.ID); err == nil {
			switch current.Status {
			case models.SandboxStatusRunning:
				s.MarkResidentReady(sid, sb.ID)
			case models.SandboxStatusError:
				s.MarkResidentStartFailed(sid, sb.ID, current.Error)
			default:
			}
		}
	} else if err := s.BindOpeningResident(sid, sb.ID); err != nil {
		return err
	}
	// The new container is born on this model. Later switches compare against it.
	return s.RememberAppliedRoute(sid, chatConfigurationID(row), model, row.CurrentReasoningEffort, row.CurrentServiceTier)
}

func (s *SoloService) onSandboxRecovered(sandboxID uint) {
	rows := s.SessionsWithResidentStatus(sandboxID, models.SoloStatusStarting)
	for _, row := range rows {
		if s.MarkResidentRecovered(row.ID) {
			s.publishStatus(row.ID)
		}
	}
	if s.setSandboxPaused(sandboxID, false) {
		s.publishRunningStatus(sandboxID)
	}
	s.retryDeferredRestores(sandboxID)
}

// onSandboxPaused tells open pages once that a running resident was paused by
// the provider; the next recovery clears the mark and publishes again.
func (s *SoloService) onSandboxPaused(sandboxID uint) {
	if !s.setSandboxPaused(sandboxID, true) {
		return
	}
	rows := s.SessionsWithResidentStatuses(sandboxID, []models.SoloStatus{models.SoloStatusRunning, models.SoloStatusStopped})
	for _, row := range rows {
		s.publishStatus(row.ID)
	}
}

// setSandboxPaused records the paused mark and reports whether it changed.
func (s *SoloService) setSandboxPaused(sandboxID uint, paused bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pausedSandboxes == nil {
		s.pausedSandboxes = map[uint]bool{}
	}
	if s.pausedSandboxes[sandboxID] == paused {
		return false
	}
	if paused {
		s.pausedSandboxes[sandboxID] = true
	} else {
		delete(s.pausedSandboxes, sandboxID)
	}
	return true
}

func (s *SoloService) publishRunningStatus(sandboxID uint) {
	rows := s.SessionsWithResidentStatus(sandboxID, models.SoloStatusRunning)
	for _, row := range rows {
		s.publishStatus(row.ID)
	}
}

// onSandboxGone marks sessions whose sandbox was destroyed outside Close.
func (s *SoloService) onSandboxGone(sandboxID uint) {
	rows := s.SessionsWithResidentStatuses(sandboxID, []models.SoloStatus{models.SoloStatusStarting, models.SoloStatusRunning})
	for _, r := range rows {
		message := prompts.Text(r.Language(), prompts.StatusSandboxGone, nil)
		if !s.MarkResidentGone(r.ID, sandboxID, message) {
			continue
		}
		if c := s.lookup(r.ID); c != nil {
			c.sess.Cancel(true)
		}
		s.clearDeferredQueue(r.ID)
		s.publishStatus(r.ID)
	}
}

// ReconcileSandboxReferences repairs dangling bindings left by older startup
// reconciliation, even when there is no sandbox row left to invoke its hook.
func (s *SoloService) ReconcileSandboxReferences() {
	rows := s.StartingOrRunningWithResident()
	for _, row := range rows {
		exists, err := s.residentRecords.HasResident(row.SandboxID)
		if err == nil && !exists {
			s.onSandboxGone(row.SandboxID)
		}
	}
}

func (s *SoloService) destroySandbox(ctx context.Context, sandboxID uint) error {
	if sandboxID == 0 || s.sbx == nil {
		return nil
	}
	return s.sbx.CancelSandbox(ctx, sandboxID)
}
