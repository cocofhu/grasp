package store

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

// WorkspaceCapture contains the persistent owner inputs used for capture.
type WorkspaceCapture struct {
	ID       string
	Restarts int
	Repos    []models.SessionRepo
}

func (s *Records) InitialWorkspaceCapture(ctx context.Context, id string) (WorkspaceCapture, error) {
	return readWorkspaceCapture(s.connection().WithContext(ctx).Where("id = ?", id))
}

func (s *Records) ResidentWorkspaceCapture(ctx context.Context, threadID string, sandboxID uint) (WorkspaceCapture, error) {
	return readWorkspaceCapture(s.connection().WithContext(ctx).Where("id = ? AND sandbox_id = ?", threadID, sandboxID))
}

func readWorkspaceCapture(q *gorm.DB) (WorkspaceCapture, error) {
	var row models.SoloSession
	err := q.Take(&row).Error
	return WorkspaceCapture{ID: row.ID, Restarts: row.Restarts, Repos: row.Repos}, err
}

func (s *Records) CurrentWorkspaceID(ctx context.Context, id string) (uint, error) {
	var row models.SoloSession
	err := s.connection().WithContext(ctx).Select("sandbox_id").Where("id = ?", id).Take(&row).Error
	return row.SandboxID, err
}
