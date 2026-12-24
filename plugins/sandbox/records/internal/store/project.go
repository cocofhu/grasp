package store

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

// ProjectResident reads the durable allocation, including stopped guests.
// The unique project key arbitrates admission across service processes.
func (s *Records) ProjectResident(ctx context.Context, projectOwner, projectID string) (*sandboxrecord.Resident, error) {
	var row sandboxschema.Sandbox
	res := s.db.For(ctx).Where("project_id = ? AND project_owner = ?", projectID, projectOwner).Limit(1).Find(&row)
	if res.Error != nil || res.RowsAffected == 0 {
		return nil, res.Error
	}
	return (*sandboxrecord.Resident)(&row), nil
}

// RetryProjectStart only replaces a failed initial reservation. A previously
// running guest must go through recovery, never through a fresh clone.
// Replace the bootstrap selection and reservation in one conditional write.
func (s *Records) RetryProjectStart(ctx context.Context, reservation string, row *sandboxrecord.Resident) error {
	db := s.db.For(ctx)
	now, err := leaseTime(db)
	if err != nil {
		return err
	}
	r := db.Session(&gorm.Session{NowFunc: func() time.Time { return now }}).Model(&sandboxschema.Sandbox{}).Where("id = ? AND name = ? AND status = ? AND cleanup_pending = ? AND start_state = ?", row.ID, reservation, sandboxstate.SandboxStatusError, false, sandboxstate.SandboxStartReleased).
		Select("Status", "StartState", "Name", "Token", "Repos", "Error", "CreatedAt", "SupportsACP", "SupportsIDE").
		Updates(&sandboxschema.Sandbox{
			Status: sandboxstate.SandboxStatusCreating, StartState: row.StartState, Name: row.Name,
			Token: row.Token, Repos: row.Repos, CreatedAt: now,
		})
	if r.Error == nil && r.RowsAffected != 1 {
		return errors.New("guest allocation changed")
	}
	return r.Error
}

func (s *Records) RecordPaused(observed *sandboxrecord.Resident) bool {
	r := s.runningAllocation(observed).Update("status", sandboxstate.SandboxStatusStopped)
	return r.Error == nil && r.RowsAffected == 1
}

// LockStartup confirms the same allocation is still current. Retrying a
// released project reuses its numeric ID but changes its reservation name.
func (s *Records) LockStartup(ctx context.Context, observed *sandboxrecord.Resident) error {
	var live sandboxschema.Sandbox
	return s.db.For(ctx).WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").
		Where("id = ? AND name = ? AND status = ?", observed.ID, observed.Name, observed.Status).Take(&live).Error
}
