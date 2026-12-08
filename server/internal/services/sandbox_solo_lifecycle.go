package services

import (
	"context"
	"errors"
	"time"

	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/solobackup"

	"github.com/rs/zerolog/log"
)

// soloStopTimeout bounds archiving and uploading one workspace.
const soloStopTimeout = 60 * time.Minute

// SetBackupStore wires where stopped workspaces are archived.
func (s *SoloService) SetBackupStore(store solobackup.Store) {
	if s.sbx != nil {
		s.sbx.SetBackupStore(store)
	}
}

func (s *SoloService) finishStop(row models.SoloSession) {
	ctx, cancel := context.WithTimeout(context.Background(), soloStopTimeout)
	defer cancel()
	if err := s.sbx.Reclaim(ctx, row.SandboxID); err != nil {
		if errors.Is(err, sandbox.ErrPausePending) {
			return // Keep the existing saving view while release is reconciled.
		}
		status := models.SoloStatusStopping
		if sb, getErr := s.sbx.Get(row.SandboxID); getErr == nil {
			if sb.Status == models.SandboxStatusStopped && sb.RecoveryPhase == models.SandboxRecoveryPhaseUnset {
				status = models.SoloStatusStopped
			}
			if sb.Status == models.SandboxStatusRunning {
				status = models.SoloStatusRunning
			}
		}
		incomplete := prompts.Args{"Detail": err}
		s.db.Model(&models.SoloSession{}).Where("id = ? AND status = ?", row.ID, models.SoloStatusStopping).
			Updates(map[string]any{"status": status, "error": prompts.StoredFailureText(row.Language(), prompts.NewError(prompts.StatusStopIncomplete, incomplete))})
		s.AppendSystem(row.ID, prompts.StatusStopIncomplete, incomplete)
		s.publishStatus(row.ID)
		return
	}
	s.db.Model(&models.SoloSession{}).Where("id = ? AND status IN ?", row.ID, []models.SoloStatus{models.SoloStatusRunning, models.SoloStatusStopping, models.SoloStatusStopped}).Updates(map[string]any{"status": models.SoloStatusStopped, "error": ""})
	s.AppendSystem(row.ID, prompts.StatusStoppedSaved, nil)
	s.publishStatus(row.ID)
}

func (s *SoloService) finishResume(row models.SoloSession) {
	ctx := context.Background()
	if row.SandboxID != 0 {
		warm, err := s.sbx.ResumeSolo(ctx, row.SandboxID)
		if err == nil {
			updates := map[string]any{"status": models.SoloStatusRunning, "error": ""}
			if !warm && s.HasDialogue(row.ID) {
				updates["resume_context_pending"] = true
			}
			s.db.Model(&models.SoloSession{}).Where("id = ? AND status IN ?", row.ID, []models.SoloStatus{models.SoloStatusStarting, models.SoloStatusRunning}).Updates(updates)
			s.AppendSystem(row.ID, prompts.StatusResumed, nil)
			s.publishStatus(row.ID)
			return
		}
		if !errors.Is(err, sandboxapi.ErrSoloSandboxGone) {
			s.failResume(row, err)
			return
		}
	}

	s.failResume(row, prompts.NewError(prompts.StatusResumeNoPoint, nil))
}

func (s *SoloService) failResume(row models.SoloSession, err error) {
	log.Warn().Err(err).Str("session", row.ID).Msg("solo resume failed; session kept stopped")
	msg := prompts.StoredFailureText(row.Language(), prompts.NewError(prompts.StatusResumeIncomplete, prompts.Args{"Detail": err}))
	s.db.Model(&models.SoloSession{}).Where("id = ? AND status = ?", row.ID, models.SoloStatusStarting).
		Updates(map[string]any{"status": models.SoloStatusStopped, "error": msg})
	s.publishStatus(row.ID)
}
