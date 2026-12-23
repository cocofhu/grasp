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
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	conversationrecords "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
)

// Close revokes this chat's grants immediately. Publish the terminal state
// only after its worker has been released, without stopping the project.
func (s *Service) Close(ctx context.Context, id, user string) (*ConversationView, error) {
	row, err := s.requireWritable(id, user)
	if err != nil {
		return nil, err
	}
	if row.Status == models.ConversationStatusClosed {
		return s.Get(ctx, id, user)
	}
	if row.Status != models.ConversationStatusClosing {
		next := *row
		next.ToolToken = ""
		next.Status = models.ConversationStatusClosing
		if err := s.changeChat(ctx, row, &next); err != nil {
			return nil, err
		}
		row = &next
	}
	if err := s.finishClose(ctx, row); err != nil {
		return nil, err
	}
	return s.Get(ctx, id, user)
}

// changeChat treats a lost comparison as a conflict, never as a successful
// operation on the new incarnation.
func (s *Service) changeChat(ctx context.Context, row, next *conversationapi.Session) error {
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
		if next.Status == models.ConversationStatusClosed &&
			current.Status == next.Status && current.ChatVersion == row.ChatVersion+1 && current.ChatID == row.ChatID {
			return nil
		}
		return conversationErr(http.StatusConflict, apperr.RequestConflict, "session changed during transition")
	}
	s.publishStatus(row.ID)
	return nil
}

func (s *Service) finishClose(ctx context.Context, pending *conversationapi.Session) error {
	// Serialize cancellation of the in-memory queue with both manual and
	// background release. A stale snapshot must never cancel a new turn.
	if _, busy := s.releasing.LoadOrStore(pending.ID, struct{}{}); busy {
		return conversationErr(http.StatusConflict, apperr.SessionBusy, "session is still closing")
	}
	defer s.releasing.Delete(pending.ID)
	row, err := s.Load(pending.ID)
	if err != nil {
		return err
	}
	if row.Status != models.ConversationStatusClosing || row.ChatVersion != pending.ChatVersion {
		return conversationErr(http.StatusConflict, apperr.RequestConflict, "stale cleanup request")
	}
	if err := s.runtime.StopClosing(row.ID, func(txCtx context.Context) error {
		if err := s.LockSession(txCtx, row.ID); err != nil {
			return err
		}
		current, err := s.ChatBinding(txCtx, row.ID)
		if err != nil {
			return err
		}
		if !current.Closing || current.ChatVersion != row.ChatVersion || current.ChatID != row.ChatID {
			return conversationErr(http.StatusConflict, apperr.RequestConflict, "stale cleanup request")
		}
		return nil
	}); err != nil {
		return err
	}
	if row.SandboxID != 0 && row.ChatID != "" {
		if s.env == nil {
			return errors.New("project runtime unavailable")
		}
		if err := s.env.CloseChat(ctx, conversationrecords.BindingFor(row)); err != nil {
			stored := s.SaveConversationCloseError(row, prompts.StoredFailureText(lang.EN, err))
			s.publishStatus(row.ID)
			return errors.Join(err, stored)
		}
	}
	next := *row
	next.Status = models.ConversationStatusClosed
	if err := s.changeChat(ctx, row, &next); err != nil {
		return err
	}
	s.collectAttachments()
	return nil
}

// RecoverSessions retries unfinished releases after a crash or a transient
// gateway failure. Restore queued turns first so an unreachable guest does
// not delay unrelated sessions.
func (s *Service) RecoverSessions(ctx context.Context) {
	s.RestoreQueuedTurns()
	rows, err := s.PendingChatCloses(ctx)
	if err != nil {
		log.Warn().Err(err).Msg("conversation: cannot read pending chat releases")
		return
	}
	for i := range rows {
		if ctx.Err() != nil {
			return
		}
		attempt, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := s.finishClose(attempt, &rows[i])
		cancel()
		if err != nil {
			log.Warn().Err(err).Str("session", rows[i].ID).Msg("conversation: chat release deferred")
		}
	}
}

// Restart allocates a fresh worker identity in the original project.
func (s *Service) Restart(ctx context.Context, id, user string) (*ConversationView, error) {
	row, err := s.requireWritable(id, user)
	if err != nil {
		return nil, err
	}
	if row.Status != models.ConversationStatusClosed && row.Status != models.ConversationStatusError {
		return nil, conversationErr(http.StatusConflict, apperr.RequestConflict, "only closed or failed sessions can restart")
	}
	if c := s.lookup(id); c != nil && !c.sess.Ready() {
		return nil, conversationErr(http.StatusConflict, apperr.SessionBusy, "session is still closing")
	}
	if pending, err := s.runtime.PendingStore().HasPending(row.ID); err != nil {
		return nil, err
	} else if pending {
		return nil, conversationErr(http.StatusConflict, apperr.SessionBusy, "previous session has unfinished work")
	}
	if _, err := s.selection.Agent(row); err != nil {
		return nil, err
	}
	loc, err := s.projects.Resolve(ctx, user, row.ProjectID, row.SpaceID)
	if err != nil {
		return nil, err
	}
	if !loc.Ready || loc.Dir != row.WorkDir {
		return nil, conversationErr(http.StatusConflict, apperr.RequestConflict, "workspace is not ready")
	}
	sb, err := s.env.ProjectSandbox(ctx, user, loc.ProjectID, loc.Repos)
	if err != nil {
		return nil, err
	}
	next := *row
	next.Status = models.ConversationStatusRunning
	if starting(sb.Status) {
		next.Status = models.ConversationStatusStarting
	}
	next.SandboxID = sb.ID
	next.ToolToken = rand.Text() + rand.Text()
	next.ChatID = uuid.NewString()
	next.Restarts++
	if err := s.publishSession(ctx, user, loc, func(txCtx context.Context) error {
		changed, err := s.TransitionChat(txCtx, row, &next)
		if err == nil && !changed {
			return conversationErr(http.StatusConflict, apperr.RequestConflict, "session changed during transition")
		}
		return err
	}); err != nil {
		return nil, err
	}
	if next.Status == models.ConversationStatusStarting {
		s.syncStartup(&next)
	}
	s.publishStatus(row.ID)
	return s.Get(ctx, id, user)
}
