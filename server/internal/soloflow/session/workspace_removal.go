package session

import (
	"context"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	projectapi "github.com/cocofhu/grasp/internal/projects/api"
)

// requireWritable leaves saved history and individual deletion available
// while preventing any action from starting a new worker in a removed tree.
func (s *SoloService) requireWritable(id, user string) (*models.SoloSession, error) {
	row, err := s.Require(id, user)
	if err == nil && row.WorkspaceDeleted {
		return nil, soloErr(http.StatusConflict, apperr.WorkspaceUnavailable, "workspace was deleted")
	}
	return row, err
}

func (s *SoloService) checkSessionIdle(id string) error {
	if s.runtime.SoloRecoveryPending(id) {
		return soloErr(http.StatusConflict, apperr.SessionBusy, "session is still recovering")
	}
	if c := s.lookup(id); c != nil && !c.sess.Ready() {
		return soloErr(http.StatusConflict, apperr.SessionBusy, "session is still stopping")
	}
	return nil
}

func (s *SoloService) inactiveWorkspaceSessions(ctx context.Context, user, projectID string, ids []string) ([]models.SoloSession, error) {
	rows, err := s.WorkspaceSessions(ctx, user, projectID, ids)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		switch row.Status {
		case models.SoloStatusStopped, models.SoloStatusClosed, models.SoloStatusError:
		default:
			return nil, soloErr(http.StatusConflict, apperr.SessionCloseRequired, "close sessions before workspace removal")
		}
		if err := s.checkSessionIdle(row.ID); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

// PreviewWorkspaceSessions projects only the fields needed for confirmation.
// Include every status regardless of the sidebar's search and pagination.
func (s *SoloService) PreviewWorkspaceSessions(ctx context.Context, user, projectID string, ids []string) ([]projectapi.RemovalSession, error) {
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
func (s *SoloService) CheckWorkspaceSessions(ctx context.Context, user, projectID string, ids []string) error {
	_, err := s.inactiveWorkspaceSessions(ctx, user, projectID, ids)
	return err
}

func (s *SoloService) RetireWorkspaceSessions(ctx context.Context, user, projectID string, ids []string, remove bool) error {
	rows, err := s.inactiveWorkspaceSessions(ctx, user, projectID, ids)
	if err != nil {
		return err
	}
	if err := s.RetireWorkspaceRows(ctx, rows, remove, deleteSessionChanges); err != nil {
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
