package store

import (
	"context"
	"fmt"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
)

// Occupied counts compute slots that have not been released by the provider.
func (s *Records) Occupied() (int64, error) {
	return s.CountOccupied(context.Background())
}

func (s *Records) CountOccupied(ctx context.Context) (int64, error) {
	var used int64
	err := s.db.For(ctx).Model(&models.Sandbox{}).Where("status <> ? AND start_state <> ?", models.SandboxStatusStopped, models.SandboxStartReleased).Count(&used).Error
	return used, err
}

func (s *Records) Insert(row *models.Sandbox) error {
	return s.db.For(context.Background()).Create(row).Error
}

func (s *Records) InsertAdmitted(ctx context.Context, resident *sandboxrecord.Resident) error {
	return s.db.For(ctx).Create((*models.Sandbox)(resident)).Error
}

func (s *Records) ReservationStatus(ctx context.Context, id uint) (models.SandboxStatus, error) {
	var row models.Sandbox
	err := s.db.For(ctx).First(&row, id).Error
	return row.Status, err
}

func (s *Records) ReserveRecovery(id uint) error {
	return s.ReserveRecoveryInTransaction(context.Background(), id)
}

func (s *Records) ReserveRecoveryInTransaction(ctx context.Context, id uint) error {
	result := s.db.For(ctx).Model(&models.Sandbox{}).Where("id = ? AND status = ?", id, models.SandboxStatusStopped).
		Updates(map[string]any{"status": models.SandboxStatusResuming, "updated_at": time.Now()})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("sandbox changed while reserving recovery capacity")
	}
	return nil
}

func (s *Records) ReleaseRecovery(id uint) error {
	return s.connection().Model(&models.Sandbox{}).Where("id = ? AND status = ?", id, models.SandboxStatusResuming).
		Update("status", models.SandboxStatusStopped).Error
}
