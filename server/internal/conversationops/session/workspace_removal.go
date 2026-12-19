package session

import (
	"context"
	"net/http"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/apperr"
	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
	"github.com/cocofhu/grasp/internal/models"
	projectapi "github.com/cocofhu/grasp/internal/projects/api"
	changes "github.com/cocofhu/grasp/internal/workspacechanges/api/capture"
)

// requireWritable leaves saved history and individual deletion available
// while preventing any action from starting a new worker in a removed tree.
func (s *ConversationService) requireWritable(id, user string) (*conversationapi.Session, error) {
	row, err := s.Require(id, user)
	if err == nil && row.WorkspaceDeleted {
		return nil, conversationErr(http.StatusConflict, apperr.WorkspaceUnavailable, "workspace was deleted")
	}
	return row, err
}

func (s *ConversationService) checkSessionIdle(id string) error {
	if s.runtime.ConversationRecoveryPending(id) {
		return conversationErr(http.StatusConflict, apperr.SessionBusy, "session is still recovering")
	}
	if c := s.lookup(id); c != nil && !c.sess.Ready() {
		return conversationErr(http.StatusConflict, apperr.SessionBusy, "session is still stopping")
	}
	return nil
}

func (s *ConversationService) inactiveWorkspaceSessions(ctx context.Context, user, projectID string, ids []string) ([]conversationapi.Session, error) {
	rows, err := s.WorkspaceSessions(ctx, user, projectID, ids)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		switch row.Status {
		case models.ConversationStatusClosed, models.ConversationStatusError:
		default:
			return nil, conversationErr(http.StatusConflict, apperr.SessionCloseRequired, "close sessions before workspace removal")
		}
		if err := s.checkSessionIdle(row.ID); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

// PreviewWorkspaceSessions projects only the fields needed for confirmation.
// Include every status regardless of the sidebar's search and pagination.
func (s *ConversationService) PreviewWorkspaceSessions(ctx context.Context, user, projectID string, ids []string) ([]projectapi.RemovalSession, error) {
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
func (s *ConversationService) CheckWorkspaceSessions(ctx context.Context, user, projectID string, ids []string) error {
	_, err := s.inactiveWorkspaceSessions(ctx, user, projectID, ids)
	return err
}

func (s *ConversationService) RetireWorkspaceSessions(ctx context.Context, user, projectID string, ids []string, remove bool) error {
	rows, err := s.inactiveWorkspaceSessions(ctx, user, projectID, ids)
	if err != nil {
		return err
	}
	retained := make(map[string]bool)
	if !remove {
		for _, row := range rows {
			retained[row.SpaceID] = true
		}
	}
	var expired []string
	for _, id := range ids {
		if !retained[id] {
			expired = append(expired, id)
		}
	}
	if err := s.RetireWorkspaceRows(ctx, rows, remove, deleteSessionChanges, func(tx *gorm.DB) error {
		return changes.RetireSpaces(tx, expired)
	}); err != nil {
		return err
	}
	for _, row := range rows {
		if !remove && s.lookup(row.ID) != nil {
			s.publishStatus(row.ID)
		}
		s.runtime.Forget(row.ID)
	}
	return nil
}
