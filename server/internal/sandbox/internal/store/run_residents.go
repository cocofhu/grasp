package store

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
)

func (s *Records) RunResidentIDs(runID string) ([]uint, error) {
	var rows []models.Sandbox
	if err := s.connection().Select("id").Where("run_id = ? AND purpose = ?", runID, "run").Find(&rows).Error; err != nil {
		return nil, err
	}
	ids := make([]uint, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	return ids, nil
}

// CancelRunResidents makes intent durable for the entire Run before provider cleanup.
func (s *Records) CancelRunResidents(ctx context.Context, runID string) ([]sandboxapi.RunCleanupResident, error) {
	var rows []models.Sandbox
	db := s.connection().WithContext(ctx)
	if err := db.Where("run_id = ?", runID).Find(&rows).Error; err != nil {
		return nil, err
	}
	if err := db.Model(&models.Sandbox{}).Where("run_id = ?", runID).Update("cleanup_pending", true).Error; err != nil {
		return nil, err
	}
	residents := make([]sandboxapi.RunCleanupResident, len(rows))
	for i, row := range rows {
		residents[i] = sandboxapi.RunCleanupResident{ID: row.ID, Name: row.Name}
	}
	return residents, nil
}
