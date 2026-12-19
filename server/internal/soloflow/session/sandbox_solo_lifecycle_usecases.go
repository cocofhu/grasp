package session

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	soloapi "github.com/cocofhu/grasp/internal/solo/api"
	solo "github.com/cocofhu/grasp/internal/solo/api/storage"
	"github.com/cocofhu/grasp/internal/soloflow"
)

func soloLifecycleTarget(row *soloapi.Session) soloflow.SessionTarget {
	return soloflow.SessionTarget{Status: row.Status, SandboxID: row.SandboxID}
}

// stopChat publishes the terminal state only after the guest acknowledged
// release. The stopping row is the durable retry record, including its target.
func (s *SoloService) stopChat(ctx context.Context, id, user string, status models.SoloStatus) (*SoloSessionView, error) {
	row, err := s.requireWritable(id, user)
	if err != nil {
		return nil, err
	}
	if row.Status == status {
		return s.Get(ctx, id, user)
	}
	closing := status == models.SoloStatusClosed
	if row.Status == models.SoloStatusStopping {
		if row.CloseRequested != closing {
			return nil, soloErr(http.StatusConflict, apperr.SessionBusy, "a different stop is pending")
		}
	} else {
		if !closing && row.Status != models.SoloStatusRunning && row.Status != models.SoloStatusStarting {
			return nil, soloErr(http.StatusConflict, apperr.SessionNotRunning, "session is not running")
		}
		next := *row
		next.ToolToken = ""
		if row.Status == models.SoloStatusStopped {
			// Stop already released this worker.
			next.Status = models.SoloStatusClosed
		} else {
			next.Status = models.SoloStatusStopping
			next.CloseRequested = closing
		}
		if err := s.changeChat(ctx, row, &next); err != nil {
			return nil, err
		}
		row = &next
	}
	if row.Status == models.SoloStatusStopping {
		if err := s.finishStop(ctx, row); err != nil {
			return nil, err
		}
	}
	return s.Get(ctx, id, user)
}

// changeChat treats a lost comparison as a conflict, never as a successful
// operation on the new incarnation.
func (s *SoloService) changeChat(ctx context.Context, row, next *soloapi.Session) error {
	changed, err := s.TransitionChat(ctx, row, next)
	if err != nil {
		return err
	}
	if !changed {
		current, err := s.Require(row.ID, row.UserID)
		if err != nil {
			return err
		}
		// A competing release may already have committed this exact result.
		if (next.Status == models.SoloStatusClosed || next.Status == models.SoloStatusStopped) &&
			current.Status == next.Status && current.ChatVersion == row.ChatVersion+1 && current.ChatID == row.ChatID {
			return nil
		}
		return soloErr(http.StatusConflict, apperr.RequestConflict, "session changed during transition")
	}
	s.publishStatus(row.ID)
	return nil
}

func (s *SoloService) finishStop(ctx context.Context, pending *soloapi.Session) error {
	// Serialize cancellation of the in-memory queue with both manual and
	// background release. A stale snapshot must never cancel a new turn.
	if _, busy := s.releasing.LoadOrStore(pending.ID, struct{}{}); busy {
		return soloErr(http.StatusConflict, apperr.SessionBusy, "session is still stopping")
	}
	defer s.releasing.Delete(pending.ID)
	row, err := s.Load(pending.ID)
	if err != nil {
		return err
	}
	if row.Status != models.SoloStatusStopping || row.ChatVersion != pending.ChatVersion {
		return soloErr(http.StatusConflict, apperr.RequestConflict, "stale cleanup request")
	}
	c := s.lookup(row.ID)
	if c != nil {
		if err := c.sess.CancelChecked(true); err != nil {
			return err
		}
	}
	// A draining worker still needs its durable claim to save partial output.
	// It removes the active row after committing the transcript.
	if c == nil || c.sess.Ready() {
		if err := s.runtime.ClearStopped(row.ID); err != nil {
			return err
		}
	}
	if row.SandboxID != 0 && row.ChatID != "" {
		if s.env == nil {
			return errors.New("project runtime unavailable")
		}
		if err := s.env.CloseChat(ctx, solo.BindingFor(row)); err != nil {
			stored := s.SaveSoloCloseError(row, prompts.StoredFailureText(row.Language(), err))
			s.publishStatus(row.ID)
			return errors.Join(err, stored)
		}
	}
	next := *row
	next.Status = models.SoloStatusStopped
	if row.CloseRequested {
		next.Status = models.SoloStatusClosed
	}
	next.CloseRequested = false
	return s.changeChat(ctx, row, &next)
}

// RecoverSessions retries unfinished releases after a crash or a transient
// gateway failure. Restore queued turns first so an unreachable guest does
// not delay unrelated sessions.
func (s *SoloService) RecoverSessions(ctx context.Context) {
	s.RestoreQueuedTurns()
	rows, err := s.PendingChatStops(ctx)
	if err != nil {
		log.Warn().Err(err).Msg("solo: cannot read pending chat releases")
		return
	}
	for i := range rows {
		if ctx.Err() != nil {
			return
		}
		attempt, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := s.finishStop(attempt, &rows[i])
		cancel()
		if err != nil {
			log.Warn().Err(err).Str("session", rows[i].ID).Msg("solo: chat release deferred")
		}
	}
}

func (s *SoloService) Stop(ctx context.Context, id, user string) (*SoloSessionView, error) {
	return s.stopChat(ctx, id, user, models.SoloStatusStopped)
}

func (s *SoloService) Close(ctx context.Context, id, user string) (*SoloSessionView, error) {
	return s.stopChat(ctx, id, user, models.SoloStatusClosed)
}

func (s *SoloService) Resume(ctx context.Context, id, user string) (*SoloSessionView, error) {
	return s.reopenChat(ctx, id, user, false)
}

func (s *SoloService) Restart(ctx context.Context, id, user string) (*SoloSessionView, error) {
	return s.reopenChat(ctx, id, user, true)
}

func (s *SoloService) reopenChat(ctx context.Context, id, user string, restart bool) (*SoloSessionView, error) {
	row, err := s.requireWritable(id, user)
	if err != nil {
		return nil, err
	}
	if row.Status != models.SoloStatusStopped && (!restart || (row.Status != models.SoloStatusClosed && row.Status != models.SoloStatusError)) {
		return nil, soloErr(http.StatusConflict, apperr.SessionNotStopped, "session is not stopped")
	}
	if c := s.lookup(id); c != nil && !c.sess.Ready() {
		return nil, soloErr(http.StatusConflict, apperr.SessionBusy, "session is still stopping")
	}
	if pending, err := s.runtime.PendingStore().HasPending(soloPendingSurface, row.ID); err != nil {
		return nil, err
	} else if pending {
		return nil, soloErr(http.StatusConflict, apperr.SessionBusy, "previous session has unfinished work")
	}
	if _, err := s.sessionAgent(row); err != nil {
		return nil, err
	}
	loc, err := s.projects.Resolve(ctx, user, row.ProjectID, row.SpaceID)
	if err != nil {
		return nil, err
	}
	if !loc.Ready || loc.Dir != row.WorkDir {
		return nil, soloErr(http.StatusConflict, apperr.RequestConflict, "workspace is not ready")
	}
	sb, err := s.env.ProjectSandbox(ctx, user, loc.ProjectID, loc.Repos)
	if err != nil {
		return nil, err
	}
	next := *row
	next.Status = models.SoloStatusRunning
	if starting(sb.Status) {
		next.Status = models.SoloStatusStarting
	}
	next.SandboxID = sb.ID
	next.ToolToken = rand.Text() + rand.Text()
	if restart {
		next.ChatID = uuid.NewString()
		next.Restarts++
	}
	if err := s.publishSession(ctx, user, loc, func(txCtx context.Context) error {
		changed, err := s.TransitionChat(txCtx, row, &next)
		if err == nil && !changed {
			return soloErr(http.StatusConflict, apperr.RequestConflict, "session changed during transition")
		}
		return err
	}); err != nil {
		return nil, err
	}
	if next.Status == models.SoloStatusStarting {
		s.syncStartup(&next)
	}
	s.publishStatus(row.ID)
	return s.Get(ctx, id, user)
}

// Wake resumes the current resident with the same recovery lock as a running turn.
func (s *SoloService) Wake(ctx context.Context, id, user string) (*SoloSessionView, error) {
	row, err := s.requireWritable(id, user)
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
