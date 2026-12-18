package session

import (
	"context"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	folderapi "github.com/cocofhu/grasp/internal/folders/api"
	"github.com/cocofhu/grasp/internal/models"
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

func (s *SoloService) inactiveWorkspaceSessions(ctx context.Context, user, folderID string, ids []string) ([]models.SoloSession, error) {
	rows, err := s.WorkspaceSessions(ctx, user, folderID, ids)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		switch row.Status {
		case models.SoloStatusStopped, models.SoloStatusClosed, models.SoloStatusError:
		default:
			return nil, soloErr(http.StatusConflict, apperr.SessionCloseRequired, "close sessions before workspace removal")
		}
		if c := s.lookup(row.ID); c != nil && !c.sess.Ready() || s.runtime.Deferred(row.ID) {
			return nil, soloErr(http.StatusConflict, apperr.SessionBusy, "session is still stopping")
		}
	}
	return rows, nil
}

// PreviewWorkspaceSessions projects only the fields needed for confirmation.
// Include every status regardless of the sidebar's search and pagination.
func (s *SoloService) PreviewWorkspaceSessions(ctx context.Context, user, folderID string, ids []string) ([]folderapi.RemovalSession, error) {
	rows, err := s.WorkspaceSessions(ctx, user, folderID, ids)
	if err != nil {
		return nil, err
	}
	preview := make([]folderapi.RemovalSession, len(rows))
	for i, row := range rows {
		preview[i] = folderapi.RemovalSession{ID: row.ID, SpaceID: row.SpaceID, Title: row.Title}
	}
	return preview, nil
}

// CheckWorkspaceSessions never stops a conversation on the user's behalf.
func (s *SoloService) CheckWorkspaceSessions(ctx context.Context, user, folderID string, ids []string) error {
	_, err := s.inactiveWorkspaceSessions(ctx, user, folderID, ids)
	return err
}

func (s *SoloService) RetireWorkspaceSessions(ctx context.Context, user, folderID string, ids []string, remove bool) error {
	rows, err := s.inactiveWorkspaceSessions(ctx, user, folderID, ids)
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
