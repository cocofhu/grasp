package session

import (
	"context"
	"net/http"
	"slices"

	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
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
			return conversationErr(http.StatusConflict, conversationcodes.QueueRecovering, "message queue is recovering")
		}
		if c := s.lookup(id); c != nil && !c.sess.Ready() {
			return sessionReplyPending()
		}
	}
	return checkPendingWriters(database.NewHandle(s.db).For(ctx).WithContext(ctx), ids)
}

// A peer may still be settling a reply after Close. Recheck inside the
// transaction once the versioned delete or retirement has locked the rows.
func checkPendingWriters(db *gorm.DB, ids []string) error {
	pending, err := turnqueue.HasAnyPending(db, ids)
	if err == nil && pending {
		return sessionReplyPending()
	}
	return err
}

func (s *Service) sessionsForRemoval(ctx context.Context, user, projectID string, scope projectapi.RemovalScope) ([]conversationapi.Session, error) {
	if scope.WholeProject {
		return s.ProjectSessionsForRemoval(ctx, user, projectID)
	}
	return s.WorkspaceSessions(ctx, user, projectID, scope.SpaceIDs)
}

func (s *Service) inactiveWorkspaceSessions(ctx context.Context, user, projectID string, scope projectapi.RemovalScope) ([]conversationapi.Session, error) {
	rows, err := s.sessionsForRemoval(ctx, user, projectID, scope)
	if err != nil {
		return nil, err
	}
	sessionIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		switch row.Status {
		case sessionstate.Closed, sessionstate.Error:
		case sessionstate.Closing:
			return nil, sessionClosing()
		default:
			return nil, conversationErr(http.StatusConflict, conversationcodes.SessionCloseRequired, "close sessions before workspace removal")
		}
		sessionIDs = append(sessionIDs, row.ID)
	}
	return rows, s.checkSessionsIdle(ctx, sessionIDs)
}

// PreviewWorkspaceSessions projects only the fields needed for confirmation.
// Include every session status, even if the sidebar omits the session.
func (s *Service) PreviewWorkspaceSessions(ctx context.Context, user, projectID string, scope projectapi.RemovalScope) ([]projectapi.RemovalSession, error) {
	rows, err := s.sessionsForRemoval(ctx, user, projectID, scope)
	if err != nil {
		return nil, err
	}
	preview := make([]projectapi.RemovalSession, len(rows))
	for i, row := range rows {
		preview[i] = projectapi.RemovalSession{ID: row.ID, SpaceID: row.SpaceID, Title: row.Title}
	}
	return preview, nil
}

// CloseWorkspaceSessions releases only the workers in the confirmed preview.
// Keep history intact until the workspace owner commits removal separately.
func (s *Service) CloseWorkspaceSessions(ctx context.Context, user, projectID string, scope projectapi.RemovalScope, expectedSessionIDs []string) error {
	if database.InTransaction(ctx) {
		return conversationErr(http.StatusConflict, apperr.RequestConflict, "cannot release workers inside a transaction")
	}
	if user == "" || projectID == "" || slices.Contains(scope.SpaceIDs, "") || expectedSessionIDs == nil {
		return conversationErr(http.StatusConflict, apperr.RequestConflict, "missing workspace removal confirmation")
	}
	rows, err := s.sessionsForRemoval(ctx, user, projectID, scope)
	if err != nil {
		return err
	}
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	slices.Sort(ids)
	if !slices.Equal(ids, slices.Sorted(slices.Values(expectedSessionIDs))) {
		return conversationErr(http.StatusConflict, apperr.RequestConflict, "conversation selection changed since confirmation")
	}
	if err := s.stopChats(ctx, rows, ids); err != nil {
		return err
	}
	// A new chat or a restart can race the drain. Never expand the batch.
	current, err := s.inactiveWorkspaceSessions(ctx, user, projectID, scope)
	if err != nil {
		return err
	}
	if !slices.EqualFunc(current, rows, func(a, b conversationapi.Session) bool {
		return a.ID == b.ID && a.SpaceID == b.SpaceID && a.ChatVersion == b.ChatVersion && a.Status == b.Status
	}) {
		return conversationErr(http.StatusConflict, apperr.RequestConflict, "conversations changed during workspace removal")
	}
	return nil
}

// CheckWorkspaceSessions never stops a conversation on the user's behalf.
func (s *Service) CheckWorkspaceSessions(ctx context.Context, user, projectID string, scope projectapi.RemovalScope) error {
	_, err := s.inactiveWorkspaceSessions(ctx, user, projectID, scope)
	return err
}

func (s *Service) RetireWorkspaceSessions(ctx context.Context, user, projectID string, scope projectapi.RemovalScope, remove bool) error {
	rows, err := s.inactiveWorkspaceSessions(ctx, user, projectID, scope)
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
	for _, id := range scope.SpaceIDs {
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
