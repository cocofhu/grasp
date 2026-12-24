package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

// Occupied counts compute slots that have not been released by the provider.
func (s *Records) Occupied() (int64, error) {
	return s.CountOccupied(context.Background())
}

func (s *Records) CountOccupied(ctx context.Context) (int64, error) {
	var used int64
	err := s.db.For(ctx).Model(&sandboxschema.Sandbox{}).Where("status <> ? AND start_state <> ?", sandboxstate.SandboxStatusStopped, sandboxstate.SandboxStartReleased).Count(&used).Error
	return used, err
}

func (s *Records) InsertAdmitted(ctx context.Context, resident *sandboxrecord.Resident) error {
	if !resident.HasProject() {
		return errors.New("sandbox requires a project and its owner")
	}
	db := s.db.For(ctx)
	if resident.StartState == sandboxstate.SandboxStartAllocating {
		now, err := leaseTime(db)
		if err != nil {
			return err
		}
		resident.UpdatedAt = now
	}
	return db.Create((*sandboxschema.Sandbox)(resident)).Error
}

func (s *Records) ReservationStatus(ctx context.Context, id uint, owner string) (sandboxstate.SandboxStatus, error) {
	var row sandboxschema.Sandbox
	err := s.db.For(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, id).Error
	if err == nil {
		err = liveWorkspace(s.db.For(ctx), &row)
	}
	if err == nil && (owner == "" || row.WorkspaceLeases.Writer != owner) {
		err = errLeaseLost
	}
	return row.Status, err
}

func (s *Records) ReserveRecovery(id uint) error {
	return s.ReserveRecoveryInTransaction(context.Background(), id)
}

func (s *Records) ReserveRecoveryInTransaction(ctx context.Context, id uint) error {
	result := s.db.For(ctx).Model(&sandboxschema.Sandbox{}).Where("id = ? AND status = ?", id, sandboxstate.SandboxStatusStopped).
		Updates(map[string]any{"status": sandboxstate.SandboxStatusResuming, "updated_at": time.Now()})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("sandbox changed while reserving recovery capacity")
	}
	return nil
}

func (s *Records) ReleaseOwnedRecovery(id uint, owner string) error {
	return s.withSaveOwner(id, owner, func(q *gorm.DB) error {
		return q.Where("status = ?", sandboxstate.SandboxStatusResuming).Update("status", sandboxstate.SandboxStatusStopped).Error
	})
}

func (s *Records) ReleaseRecovery(id uint) error {
	return s.connection().Model(&sandboxschema.Sandbox{}).Where("id = ? AND status = ?", id, sandboxstate.SandboxStatusResuming).
		Update("status", sandboxstate.SandboxStatusStopped).Error
}
