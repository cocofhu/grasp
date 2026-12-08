package services

import (
	"time"

	"github.com/cocofhu/grasp/internal/models"
	workspaceapi "github.com/cocofhu/grasp/internal/workspace/api"
	"gorm.io/gorm/clause"
)

// CreateFixture configures the singleton workspace row, creating it when the
// test database was migrated without the startup seed.
func (s *WorkspaceService) CreateFixture(name, description string) (workspaceapi.Profile, error) {
	now := time.Now()
	ws := models.Workspace{
		ID:          models.WorkspaceID,
		Name:        name,
		Description: description,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"name", "description", "updated_at"}),
	}).Create(&ws).Error; err != nil {
		return workspaceapi.Profile{}, err
	}
	return s.Workspace()
}
