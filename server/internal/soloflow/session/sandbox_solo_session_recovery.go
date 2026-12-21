package session

import (
	"context"
	"errors"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/sandboxops"
	"github.com/cocofhu/grasp/internal/soloflow"
)

func (s *SoloService) openSandbox(ctx context.Context, row *models.SoloSession) error {
	sid, restart := row.ID, row.Restarts
	opening := *row
	configuration, model := chatConfigurationID(row), chatModelID(row)
	language := row.Language()
	runID := ""
	if row.RunID != nil {
		runID = *row.RunID
	}
	sb, err := s.sbx.OpenSoloSandbox(ctx, soloflow.SoloSandboxOptions{
		Profile: row.AgentName, SessionID: sid, Repos: row.Repos, InitialModelID: model,
		RunID: runID, Restart: restart,
		Language:               language,
		InitialConfigurationID: configuration,
		ReasoningEffort:        row.CurrentReasoningEffort,
		ServiceTier:            row.CurrentServiceTier,
		Bind: func(admission context.Context, sandboxID uint) error {
			return s.BindOpeningResident(admission, row, sandboxID, configuration, model)
		},
		OnEnv: func(sources map[string]string) {
			s.SaveOpeningEnvironment(sid, restart, sources)
		},
		OnReady: func(sandboxID uint) {
			opening.SandboxID = sandboxID
			if s.MarkResidentReady(&opening) {
				s.publishStatus(sid)
				s.retryDeferredRestores(sandboxID)
			}
		},
		OnFail: func(sandboxID uint, err error) {
			if s.MarkResidentStartFailed(sid, sandboxID, prompts.StoredFailureText(language, err)) {
				s.publishStatus(sid)
			}
		},
	})
	if err != nil {
		return err
	}
	row.SandboxID = sb.ID
	if runID != "" {
		// A concurrent opener or a restarted process may have reused an
		// already-running reservation without receiving its ready callback.
		if current, err := s.sbx.Get(sb.ID); err == nil {
			switch current.Status {
			case models.SandboxStatusRunning:
				s.MarkResidentReady(row)
			case models.SandboxStatusError:
				s.MarkResidentStartFailed(sid, sb.ID, current.Error)
			default:
			}
		}
	}
	return nil
}

func (s *SoloService) onSandboxRecovered(sandboxID uint) {
	rows := s.SessionsWithResidentStatus(sandboxID, models.SoloStatusStarting)
	for _, row := range rows {
		s.reconcileOpening(&row)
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
		if r.RunID == nil {
			s.clearDeferredQueue(r.ID)
		} else if err := s.runtime.CancelDeferredWorkflow(context.Background(), r.ID); err != nil {
			log.Error().Err(err).Str("session", r.ID).Msg("settle workflow after sandbox loss")
		}
		s.publishStatus(r.ID)
	}
}

// ReconcileSandboxReferences repairs dangling bindings left by older startup
// reconciliation, even when there is no sandbox row left to invoke its hook.
func (s *SoloService) ReconcileSandboxReferences() {
	s.reconcileSandboxReferences(true)
}

func (s *SoloService) reconcileSandboxReferences(includeRunning bool) {
	rows, err := s.RecoverySessions(includeRunning)
	if err != nil {
		if includeRunning {
			s.retryReferences.Store(true)
		}
		return
	}
	for _, row := range rows {
		switch {
		case row.SandboxID == 0:
			s.reconcileUnboundRestart(&row)
		case row.Status == models.SoloStatusStarting:
			s.reconcileOpening(&row)
		default:
			exists, err := s.residentRecords.HasResident(row.SandboxID)
			if err != nil {
				s.retryReferences.Store(true)
			} else if !exists {
				s.onSandboxGone(row.SandboxID)
			}
		}
	}
}

func (s *SoloService) reconcileUnboundRestart(row *models.SoloSession) {
	ctx := context.Background()
	active, err := sandboxops.SoloRestart(s.db, row.ID, row.Restarts).Active(ctx)
	if err != nil || active {
		return
	}
	if row.RunID != nil {
		// OpenWorkflow can still adopt a reservation left by an older server.
		prior, err := s.residentRecords.WorkflowResident(ctx, *row.RunID, row.ID)
		if err != nil || prior != nil {
			return
		}
	}
	// A concurrent admission invalidates the unbound restart claim.
	if s.recordRestartFailure(row, prompts.Text(row.Language(), prompts.SoloSandboxStartFailed, nil)) {
		s.publishStatus(row.ID)
	}
}

func (s *SoloService) reconcileOpening(row *models.SoloSession) {
	box, err := s.residentRecords.Get(row.SandboxID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		s.onSandboxGone(row.SandboxID)
		return
	}
	if err != nil || box.ThreadID != row.ID || box.Purpose != models.SandboxPurposeSolo || box.CleanupPending ||
		box.Status != models.SandboxStatusRunning {
		return
	}
	// CompleteStart publishes running after ACP is ready. A saved guest
	// also needs the resume worker's durable reconnect acknowledgement.
	ready := models.SandboxRecoveryPhaseUnset
	if box.RecoveryKind != models.SandboxRecoveryKindUnset || len(box.RecoveryPoints) != 0 {
		ready = models.SandboxRecoveryPhaseResumed
	}
	if box.RecoveryPhase != ready {
		return
	}
	// The previous worker may have exited after extraction or after the
	// reconnect acknowledgement. Only a snapshot retains process memory.
	rebuild := ready == models.SandboxRecoveryPhaseResumed && box.RecoveryKind != models.SandboxRecoveryKindSnapshot
	if s.CompleteResume(row, rebuild) {
		s.publishStatus(row.ID)
		s.retryDeferredRestores(row.SandboxID)
	}
}

type restartAttempt struct {
	id, user string
	restarts int
}

// A binding and the error update can fail during the same write outage.
// Preserve the original error across periodic attempts to settle the restart.
func (s *SoloService) recordRestartFailure(row *models.SoloSession, message string) bool {
	key := restartAttempt{row.ID, row.UserID, row.Restarts}
	saved, err := s.SaveSoloRestartError(row, message)
	if err != nil {
		s.failedRestarts.LoadOrStore(key, message)
		log.Warn().Err(err).Str("session", row.ID).Msg("deferred Solo restart failure")
	}
	return saved
}

func (s *SoloService) retryRestartFailure(key restartAttempt) bool {
	message, ok := s.failedRestarts.Load(key)
	if !ok {
		return false
	}
	row := &models.SoloSession{ID: key.id, UserID: key.user, Restarts: key.restarts, Status: models.SoloStatusStarting}
	saved, err := s.SaveSoloRestartError(row, message.(string))
	if err != nil {
		return false
	}
	s.failedRestarts.Delete(key)
	if saved {
		s.publishStatus(key.id)
	}
	return saved
}

func (s *SoloService) destroySandbox(ctx context.Context, sandboxID uint) error {
	if sandboxID == 0 || s.sbx == nil {
		return nil
	}
	return s.sbx.CancelSandbox(ctx, sandboxID)
}
