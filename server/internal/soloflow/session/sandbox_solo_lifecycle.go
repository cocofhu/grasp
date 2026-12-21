package session

import (
	"context"
	"errors"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/solobackup"
	"github.com/cocofhu/grasp/internal/soloflow"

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
	if err := s.sbx.Reclaim(s.WithManualStop(ctx, &row), row.SandboxID); err != nil {
		if errors.Is(err, sandbox.ErrPausePending) || errors.Is(err, sandboxapi.ErrRestoreClaimLost) {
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
		message := prompts.StoredFailureText(row.Language(), prompts.NewError(prompts.StatusStopIncomplete, incomplete))
		s.RecordStopFailure(&row, status, message)
		s.AppendSystem(row.ID, prompts.StatusStopIncomplete, incomplete)
		s.publishStatus(row.ID)
		return
	}
	s.CompleteStop(&row)
	s.AppendSystem(row.ID, prompts.StatusStoppedSaved, nil)
	s.publishStatus(row.ID)
}

func (s *SoloService) finishResume(ctx context.Context, row models.SoloSession) {
	ctx = soloflow.WithResumeAttempt(ctx, row)
	if row.SandboxID != 0 {
		warm, err := s.sbx.ResumeSolo(ctx, row.SandboxID)
		if err == nil {
			s.CompleteResume(&row, !warm && s.HasDialogue(row.ID))
			s.AppendSystem(row.ID, prompts.StatusResumed, nil)
			s.publishStatus(row.ID)
			return
		}
		if errors.Is(err, soloflow.ErrSoloReconnectPending) || errors.Is(err, sandboxapi.ErrRestoreClaimLost) {
			return // Leave completion to the current owner or periodic recovery.
		}
		if !errors.Is(err, sandboxapi.ErrSoloSandboxGone) && !errors.Is(err, sandboxapi.ErrArchiveMissing) {
			s.failResume(row, err)
			return
		}
	}

	s.failResume(row, prompts.NewError(prompts.StatusResumeNoPoint, nil))
}

func (s *SoloService) failResume(row models.SoloSession, err error) {
	log.Warn().Err(err).Str("session", row.ID).Msg("solo resume failed; session kept stopped")
	msg := prompts.StoredFailureText(row.Language(), prompts.NewError(prompts.StatusResumeIncomplete, prompts.Args{"Detail": err}))
	if s.RecordResumeFailure(&row, msg) {
		s.publishStatus(row.ID)
	}
}
