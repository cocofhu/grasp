package session

import (
	"context"
	"crypto/rand"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/solo"
	"github.com/cocofhu/grasp/internal/soloflow"
	"github.com/google/uuid"
)

func soloLifecycleTarget(row *models.SoloSession) soloflow.SessionTarget {
	return soloflow.SessionTarget{Status: row.Status, SandboxID: row.SandboxID}
}

// stopChat revokes access in storage before interrupting the native process.
// The folder (including its uncommitted files) is never a teardown target.
func (s *SoloService) stopChat(ctx context.Context, id, user string, status models.SoloStatus) (*SoloSessionView, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return nil, err
	}
	if row.Status == status {
		return s.Get(ctx, id, user)
	}
	if status == models.SoloStatusStopped && row.Status != models.SoloStatusRunning && row.Status != models.SoloStatusStarting {
		return nil, soloErr(http.StatusConflict, apperr.SessionNotRunning, "session is not running")
	}
	next := *row
	next.Status = status
	next.ToolToken = ""
	changed, err := s.TransitionChat(row, &next)
	if err != nil {
		return nil, err
	}
	if changed {
		if c := s.lookup(id); c != nil {
			c.sess.Cancel(true)
		}
		s.clearDeferredQueue(id)
		s.publishStatus(id)
		if s.env != nil && row.ToolToken != "" {
			if err := s.env.CloseChat(ctx, solo.BindingFor(row)); err != nil {
				s.SaveSoloCloseError(id, prompts.StoredFailureText(row.Language(), err))
				return nil, err
			}
		}
	}
	return s.Get(ctx, id, user)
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
	row, err := s.Require(id, user)
	if err != nil {
		return nil, err
	}
	if row.Status != models.SoloStatusStopped && (!restart || (row.Status != models.SoloStatusClosed && row.Status != models.SoloStatusError)) {
		return nil, soloErr(http.StatusConflict, apperr.SessionNotStopped, "session is not stopped")
	}
	if c := s.lookup(id); c != nil && !c.sess.Ready() {
		return nil, soloErr(http.StatusConflict, apperr.SessionBusy, "session is still stopping")
	}
	if _, err := s.sessionAgent(row); err != nil {
		return nil, err
	}
	loc, err := s.folders.Resolve(ctx, user, row.FolderID, row.SpaceID)
	if err != nil {
		return nil, err
	}
	if !loc.Ready || loc.Dir != row.WorkDir {
		return nil, soloErr(http.StatusConflict, apperr.RequestConflict, "workspace is not ready")
	}
	sb, err := s.env.FolderSandbox(ctx, user, loc.FolderID, loc.Repos)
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
	changed, err := s.TransitionChat(row, &next)
	if err != nil {
		return nil, err
	}
	if changed {
		if next.Status == models.SoloStatusStarting {
			s.syncStartup(&next)
		}
		s.publishStatus(id)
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
