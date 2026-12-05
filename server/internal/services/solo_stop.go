package services

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/sandbox"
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

// Stop archives the workspace and then stops the sandbox. It returns once the
// session is "stopping"; the archive runs in the background. A failed archive
// leaves the sandbox running.
func (s *SoloService) Stop(ctx context.Context, id, user string) (*SoloSessionView, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return nil, err
	}
	switch row.Status {
	case models.SoloStatusStopped, models.SoloStatusStopping:
		return s.Get(ctx, id, user)
	case models.SoloStatusRunning:
	default:
		return nil, soloErr(http.StatusConflict, apperr.SessionNotRunning, "session is not running")
	}
	if s.sbx == nil || row.SandboxID == 0 {
		return nil, soloErr(http.StatusServiceUnavailable, apperr.BackupUnavailable, "workspace backup is unavailable")
	}
	if c := s.lookup(id); c != nil {
		if sn := c.sess.Snapshot(); sn.Busy || sn.Waiting > 0 {
			return nil, soloErr(http.StatusConflict, apperr.SessionBusy, "session is replying; stop it after the reply finishes")
		}
	}
	res := s.db.Model(&models.SoloSession{}).Where("id = ? AND status = ?", id, models.SoloStatusRunning).
		Updates(map[string]any{"status": models.SoloStatusStopping, "error": ""})
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, soloErr(http.StatusConflict, apperr.SessionNotRunning, "session is not running")
	}
	s.traceDiagnosticSession(ctx, row, "session.stop_requested", "stopping")
	s.publishStatus(id)
	go s.finishStop(sandbox.WithDiagnosticRequestID(context.Background(), sandbox.DiagnosticRequestID(ctx)), *row)
	return s.Get(ctx, id, user)
}

func (s *SoloService) finishStop(parent context.Context, row models.SoloSession) {
	ctx, cancel := context.WithTimeout(parent, soloStopTimeout)
	defer cancel()
	if err := s.sbx.Reclaim(ctx, row.SandboxID); err != nil {
		if errors.Is(err, sandbox.ErrPausePending) {
			return // Keep the existing saving view while release is reconciled.
		}
		status := models.SoloStatusStopping
		if sb, getErr := s.sbx.Get(row.SandboxID); getErr == nil {
			if sb.Status == "stopped" && sb.RecoveryPhase == "" {
				status = models.SoloStatusStopped
			}
			if sb.Status == "running" {
				status = models.SoloStatusRunning
			}
		}
		incomplete := prompts.Args{"Detail": err}
		s.db.Model(&models.SoloSession{}).Where("id = ? AND status = ?", row.ID, models.SoloStatusStopping).
			Updates(map[string]any{"status": status, "error": failureText(row.Language(), prompts.NewError(prompts.StatusStopIncomplete, incomplete))})
		s.appendSystem(row.ID, prompts.StatusStopIncomplete, incomplete)
		s.publishStatus(row.ID)
		return
	}
	s.db.Model(&models.SoloSession{}).Where("id = ? AND status IN ?", row.ID, []string{models.SoloStatusRunning, models.SoloStatusStopping, models.SoloStatusStopped}).Updates(map[string]any{"status": models.SoloStatusStopped, "error": ""})
	s.appendSystem(row.ID, prompts.StatusStoppedSaved, nil)
	s.publishStatus(row.ID)
}

// Resume always restores the newest successful recovery point.
func (s *SoloService) Resume(ctx context.Context, id, user string) (*SoloSessionView, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return nil, err
	}
	if row.Status != models.SoloStatusStopped {
		return nil, soloErr(http.StatusConflict, apperr.SessionNotStopped, "session is not stopped")
	}
	if s.sbx == nil || s.agents == nil {
		return nil, errors.New("solo unavailable")
	}
	if _, ok := s.agents.Get(row.AgentName); !ok {
		return nil, agentNotFound(row.AgentName)
	}
	now := time.Now()
	res := s.db.Model(&models.SoloSession{}).Where("id = ? AND status = ?", id, models.SoloStatusStopped).
		Updates(map[string]any{"status": models.SoloStatusStarting, "error": "", "last_active_at": &now})
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, soloErr(http.StatusConflict, apperr.SessionNotStopped, "session is not stopped")
	}
	s.traceDiagnosticSession(ctx, row, "session.resume_requested", "starting")
	s.publishStatus(id)
	go s.finishResume(sandbox.WithDiagnosticRequestID(context.Background(), sandbox.DiagnosticRequestID(ctx)), *row)
	return s.Get(ctx, id, user)
}

// Wake resumes the same resident of a running session after the provider
// paused it. The recovery lock in EnsureSoloRunning serializes it with a turn
// that wakes the sandbox on its own.
func (s *SoloService) Wake(ctx context.Context, id, user string) (*SoloSessionView, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return nil, err
	}
	if row.Status != models.SoloStatusRunning || row.SandboxID == 0 {
		return nil, soloErr(http.StatusConflict, apperr.SessionNotRunning, "session is not running")
	}
	if s.sbx == nil {
		return nil, errors.New("solo unavailable")
	}
	s.traceDiagnosticSession(ctx, row, "session.wake_requested", "starting")
	if err := s.sbx.EnsureSoloRunning(ctx, row.SandboxID); err != nil {
		if errors.Is(err, sandbox.ErrPausePending) {
			return nil, soloWrap(err, http.StatusServiceUnavailable, apperr.PausePending, "sandbox is saving a snapshot; retry shortly", nil)
		}
		var coded *apperr.Error
		if errors.As(err, &coded) {
			return nil, err
		}
		reason := failureText(lang.EN, err)
		return nil, soloWrap(err, http.StatusBadGateway, apperr.WakeFailed, "environment wake failed: "+reason,
			map[string]any{"reason": reason})
	}
	return s.Get(ctx, id, user)
}

func (s *SoloService) finishResume(ctx context.Context, row models.SoloSession) {
	if row.SandboxID != 0 {
		warm, err := s.sbx.ResumeSolo(ctx, row.SandboxID)
		if err == nil {
			updates := map[string]any{"status": models.SoloStatusRunning, "error": ""}
			if !warm && s.hasDialogue(row.ID) {
				updates["resume_context_pending"] = true
			}
			s.db.Model(&models.SoloSession{}).Where("id = ? AND status IN ?", row.ID, []string{models.SoloStatusStarting, models.SoloStatusRunning}).Updates(updates)
			s.appendSystem(row.ID, prompts.StatusResumed, nil)
			s.publishStatus(row.ID)
			return
		}
		if !errors.Is(err, ErrSoloSandboxGone) {
			s.failResume(row, err)
			return
		}
	}

	s.failResume(row, prompts.NewError(prompts.StatusResumeNoPoint, nil))
}

func (s *SoloService) failResume(row models.SoloSession, err error) {
	log.Warn().Err(err).Str("session", row.ID).Msg("solo resume failed; session kept stopped")
	msg := failureText(row.Language(), prompts.NewError(prompts.StatusResumeIncomplete, prompts.Args{"Detail": err}))
	s.db.Model(&models.SoloSession{}).Where("id = ? AND status = ?", row.ID, models.SoloStatusStarting).
		Updates(map[string]any{"status": models.SoloStatusStopped, "error": msg})
	s.publishStatus(row.ID)
}

func (s *SoloService) hasDialogue(id string) bool {
	var n int64
	s.db.Model(&models.SoloMessage{}).Where("session_id = ? AND role <> ?", id, "system").Count(&n)
	return n > 0
}
