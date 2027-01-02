package session

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/i18n"
	agentloopmsg "github.com/cocofhu/grasp/plugins/agent-loop/messages"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationrecords "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
)

// Close revokes this chat's grants immediately. Publish the terminal state
// only after its worker has been released, without stopping the project.
func (s *Service) Close(ctx context.Context, id, user string) (*ConversationView, error) {
	row, err := s.requireWritable(id, user)
	if err != nil {
		return nil, err
	}
	if err := s.closeSession(ctx, row); err != nil {
		return nil, err
	}
	return s.Get(ctx, id, user)
}

// Use the caller's versioned snapshot so a delayed group deletion cannot
// stop a worker restarted after the user requested removal.
func (s *Service) closeSession(ctx context.Context, row *conversationapi.Session) error {
	if row.Status == sessionstate.Closed {
		return nil
	}
	if row.Status != sessionstate.Closing {
		next := *row
		next.Status = sessionstate.Closing
		if err := s.changeChat(ctx, row, &next); err != nil {
			return err
		}
		row = &next
	}
	return s.finishClose(ctx, row)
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
		if next.Status == sessionstate.Closed &&
			current.Status == next.Status && current.ChatVersion == row.ChatVersion+1 && current.ChatID == row.ChatID {
			return nil
		}
		return conversationErr(http.StatusConflict, apperr.RequestConflict, "session changed during transition")
	}
	s.publishStatus(row.ID)
	return nil
}

func sessionClosing() error {
	return conversationErr(http.StatusConflict, conversationcodes.SessionClosing, "session is closing")
}

func sessionReplyPending() error {
	return conversationErr(http.StatusConflict, conversationcodes.SessionReplyPending, "session still has messages or replies in progress")
}

func (s *Service) finishClose(ctx context.Context, pending *conversationapi.Session) error {
	// Serialize cancellation of the in-memory queue with both manual and
	// background release. A stale snapshot must never cancel a new turn.
	if _, busy := s.releasing.LoadOrStore(pending.ID, struct{}{}); busy {
		return sessionClosing()
	}
	defer s.releasing.Delete(pending.ID)
	row, err := s.Load(pending.ID)
	if err != nil {
		return err
	}
	if row.Status != sessionstate.Closing || row.ChatVersion != pending.ChatVersion {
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
			stored := s.SaveConversationCloseError(row, agentloopmsg.StoredFailureText(i18n.EN, err))
			s.publishStatus(row.ID)
			return errors.Join(err, stored)
		}
	}
	next := *row
	next.Status = sessionstate.Closed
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
			log.Warn().Err(err).Str("session_ref", apperr.DiagnosticRef(rows[i].ID)).Msg("conversation: chat release deferred")
		}
	}
}

// Restart allocates a fresh worker identity in the original project.
func (s *Service) Restart(ctx context.Context, id, user string) (*ConversationView, error) {
	row, err := s.requireWritable(id, user)
	if err != nil {
		return nil, err
	}
	if row.Status == sessionstate.Closing {
		return nil, sessionClosing()
	}
	if row.Status != sessionstate.Closed && row.Status != sessionstate.Error {
		return nil, conversationErr(http.StatusConflict, apperr.RequestConflict, "only closed or failed sessions can restart")
	}
	if c := s.lookup(id); c != nil && !c.sess.Ready() {
		return nil, sessionReplyPending()
	}
	if pending, err := s.runtime.PendingStore().HasPending(row.ID); err != nil {
		return nil, err
	} else if pending {
		return nil, sessionReplyPending()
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
	sb, err := s.env.ProjectSandbox(ctx, loc.ProjectOwner, loc.ProjectID, loc.Repos)
	if err != nil {
		return nil, err
	}
	next := *row
	next.Status = sessionstate.Running
	if starting(sb.Status) {
		next.Status = sessionstate.Starting
	}
	next.SandboxID = sb.ID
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
	if next.Status == sessionstate.Starting {
		s.syncStartup(&next)
	}
	s.publishStatus(row.ID)
	return s.Get(ctx, id, user)
}
