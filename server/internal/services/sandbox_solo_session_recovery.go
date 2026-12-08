package services

import (
	"context"

	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

func (s *SoloService) openSandbox(ctx context.Context, row *models.SoloSession) error {
	sid := row.ID
	model := chatModelID(row)
	sb, err := s.sbx.OpenSoloSandbox(ctx, sandboxapi.SoloSandboxOptions{
		Profile: row.AgentName, SessionID: sid, Repos: row.Repos, InitialModelID: model,
		Language:               row.Language(),
		InitialConfigurationID: chatConfigurationID(row),
		ReasoningEffort:        row.CurrentReasoningEffort,
		ServiceTier:            row.CurrentServiceTier,
		OnEnv: func(sources map[string]string) {
			s.db.Model(&models.SoloSession{ID: sid}).Select("EnvSources").
				Updates(&models.SoloSession{EnvSources: sources})
		},
		OnReady: func(sandboxID uint) {
			res := s.db.Model(&models.SoloSession{}).
				Where("id = ? AND sandbox_id = ? AND status = ?", sid, sandboxID, models.SoloStatusStarting).
				Updates(map[string]any{"status": models.SoloStatusRunning, "error": ""})
			if res.RowsAffected > 0 {
				s.publishStatus(sid)
			}
		},
		OnFail: func(sandboxID uint, err error) {
			updates := map[string]any{"status": models.SoloStatusError, "error": prompts.StoredFailureText(row.Language(), err)}
			res := s.db.Model(&models.SoloSession{}).
				Where("id = ? AND sandbox_id = ? AND status IN ?", sid, sandboxID,
					[]models.SoloStatus{models.SoloStatusStarting, models.SoloStatusRunning}).
				Updates(updates)
			if res.RowsAffected > 0 {
				s.publishStatus(sid)
			}
		},
	})
	if err != nil {
		return err
	}
	row.SandboxID = sb.ID
	if err := s.db.Model(&models.SoloSession{}).Where("id = ?", sid).
		Updates(map[string]any{"sandbox_id": sb.ID, "status": models.SoloStatusStarting, "error": ""}).Error; err != nil {
		return err
	}
	// The new container is born on this model. Later switches compare against it.
	return s.rememberAppliedRoute(sid, chatConfigurationID(row), model, row.CurrentReasoningEffort, row.CurrentServiceTier)
}

func (s *SoloService) onSandboxRecovered(sandboxID uint) {
	var rows []models.SoloSession
	s.db.Where("sandbox_id = ? AND status = ?", sandboxID, models.SoloStatusStarting).Find(&rows)
	for _, row := range rows {
		result := s.db.Model(&models.SoloSession{}).Where("id = ? AND status = ?", row.ID, models.SoloStatusStarting).
			Updates(map[string]any{"status": models.SoloStatusRunning, "error": ""})
		if result.Error == nil && result.RowsAffected > 0 {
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
	var rows []models.SoloSession
	s.db.Where("sandbox_id = ? AND status IN ?", sandboxID, []models.SoloStatus{models.SoloStatusRunning, models.SoloStatusStopped}).Find(&rows)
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
	var rows []models.SoloSession
	s.db.Where("sandbox_id = ? AND status = ?", sandboxID, models.SoloStatusRunning).Find(&rows)
	for _, row := range rows {
		s.publishStatus(row.ID)
	}
}

// onSandboxGone marks sessions whose sandbox was destroyed outside Close.
func (s *SoloService) onSandboxGone(sandboxID uint) {
	var rows []models.SoloSession
	s.db.Where("sandbox_id = ? AND status IN ?", sandboxID,
		[]models.SoloStatus{models.SoloStatusStarting, models.SoloStatusRunning}).Find(&rows)
	for _, r := range rows {
		updates := map[string]any{"status": models.SoloStatusError, "sandbox_id": 0, "error": prompts.Text(r.Language(), prompts.StatusSandboxGone, nil)}
		result := s.db.Model(&models.SoloSession{}).Where("id = ? AND sandbox_id = ? AND status IN ?", r.ID, sandboxID,
			[]models.SoloStatus{models.SoloStatusStarting, models.SoloStatusRunning}).
			Updates(updates)
		if result.Error != nil || result.RowsAffected == 0 {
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
	var rows []models.SoloSession
	s.db.Where("status IN ? AND sandbox_id <> 0", []models.SoloStatus{models.SoloStatusStarting, models.SoloStatusRunning}).Find(&rows)
	for _, row := range rows {
		var count int64
		if err := s.db.Model(&models.Sandbox{}).Where("id = ?", row.SandboxID).Count(&count).Error; err == nil && count == 0 {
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
