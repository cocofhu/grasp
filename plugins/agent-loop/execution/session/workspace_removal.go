package session

import (
	"context"
	"net/http"

	"gorm.io/gorm"

	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	projectscodes "github.com/cocofhu/grasp/plugins/projects/api/errcodes"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

// requireWritable leaves saved history and individual deletion available
// while preventing any action from starting a new worker in a removed tree.
func (s *Service) requireWritable(id, user string) (*conversationapi.Session, error) {
	row, err := s.Require(id, user)
	if err == nil && row.WorkspaceDeleted {
		return nil, conversationErr(http.StatusConflict, projectscodes.WorkspaceUnavailable, "workspace was deleted")
	}
	return row, err
}

func (s *Service) checkSessionsIdle(ctx context.Context, ids []string) error {
	// Preflight checks the in-memory workers before opening the removal
	// transaction. Inside it, recheck the persistent session state and FIFO
	// only. A local submitter can hold the session mutex waiting for this
	// very connection (SQLite uses one connection).
	if database.InTransaction(ctx) {
		return checkPendingWriters(database.NewHandle(s.db).For(ctx).WithContext(ctx), ids)
	}
	for _, id := range ids {
		if s.runtime.ConversationRecoveryPending(id) {
			return conversationErrParams(http.StatusConflict, conversationcodes.SessionBusy, "session is still recovering", map[string]any{"reason": "recovery"})
		}
		if c := s.lookup(id); c != nil && !c.sess.Ready() {
			return conversationErrParams(http.StatusConflict, conversationcodes.SessionBusy, "session is still stopping", map[string]any{"reason": "closing"})
		}
	}
	return checkPendingWriters(database.NewHandle(s.db).For(ctx).WithContext(ctx), ids)
}

// A peer may still be settling a reply after Close. Recheck inside the
// transaction once the versioned delete or retirement has locked the rows.
func checkPendingWriters(db *gorm.DB, ids []string) error {
	pending, err := turnqueue.HasAnyPending(db, ids)
	if err == nil && pending {
		return conversationErrParams(http.StatusConflict, conversationcodes.SessionBusy, "session is still stopping", map[string]any{"reason": "closing"})
	}
	return err
}

func (s *Service) inactiveWorkspaceSessions(ctx context.Context, user, projectID string, ids []string) ([]conversationapi.Session, error) {
	rows, err := s.WorkspaceSessions(ctx, user, projectID, ids)
	if err != nil {
		return nil, err
	}
	sessionIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		switch row.Status {
		case sessionstate.Closed, sessionstate.Error:
		default:
			return nil, conversationErr(http.StatusConflict, conversationcodes.SessionCloseRequired, "close sessions before workspace removal")
		}
		sessionIDs = append(sessionIDs, row.ID)
	}
	return rows, s.checkSessionsIdle(ctx, sessionIDs)
}

// PreviewWorkspaceSessions projects only the fields needed for confirmation.
// Include every session status, even if the sidebar omits the session.
func (s *Service) PreviewWorkspaceSessions(ctx context.Context, user, projectID string, ids []string) ([]projectapi.RemovalSession, error) {
	rows, err := s.WorkspaceSessions(ctx, user, projectID, ids)
	if err != nil {
		return nil, err
	}
	preview := make([]projectapi.RemovalSession, len(rows))
	for i, row := range rows {
		preview[i] = projectapi.RemovalSession{ID: row.ID, SpaceID: row.SpaceID, Title: row.Title}
	}
	return preview, nil
}

// CheckWorkspaceSessions never stops a conversation on the user's behalf.
func (s *Service) CheckWorkspaceSessions(ctx context.Context, user, projectID string, ids []string) error {
	_, err := s.inactiveWorkspaceSessions(ctx, user, projectID, ids)
	return err
}

func (s *Service) RetireWorkspaceSessions(ctx context.Context, user, projectID string, ids []string, remove bool) error {
	rows, err := s.inactiveWorkspaceSessions(ctx, user, projectID, ids)
	if err != nil {
		return err
	}
	retained := make(map[string]bool)
	var retainedIDs []string
	if !remove {
		for _, row := range rows {
			retained[row.SpaceID] = true
			retainedIDs = append(retainedIDs, row.ID)
		}
	}
	var expired []string
	for _, id := range ids {
		if !retained[id] {
			expired = append(expired, id)
		}
	}
	if err := s.RetireWorkspaceRows(ctx, rows, remove, deleteSessionChanges, func(tx *gorm.DB) error {
		if err := checkPendingWriters(tx, retainedIDs); err != nil {
			return err
		}
		return s.retireSpaces(tx, expired)
	}); err != nil {
		return err
	}
	if remove {
		s.collectRetiredPreviews()
		s.collectAttachments()
	}
	for _, row := range rows {
		if !remove && s.lookup(row.ID) != nil {
			s.publishStatus(row.ID)
		}
		s.runtime.Forget(row.ID)
	}
	return nil
}
