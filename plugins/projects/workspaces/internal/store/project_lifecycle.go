package store

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/projectstate"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/sqlutil"
)

// ProjectLifecycle is both the write barrier and the operation receipt.
// Keep a tombstone after deletion so an old creation request cannot replay.
type ProjectLifecycle struct {
	ProjectID    string                       `gorm:"primaryKey;size:36"`
	Owner        string                       `gorm:"size:191;index:project_lifecycle_requests"`
	RequestID    string                       `gorm:"size:36;index:project_lifecycle_requests"`
	Name         string                       `gorm:"size:160"`
	Action       projectstate.LifecycleAction `gorm:"size:12"`
	HadGuest     bool
	Blocked      bool
	Pending      bool
	Failed       bool
	Deleted      bool
	Operation    string `gorm:"size:36"`
	Confirmation string `gorm:"size:64"`
	Lease        string `gorm:"size:36"`
	Until        int64
	UpdatedAt    time.Time
}

func activeProjects(q *gorm.DB) *gorm.DB {
	blocked := q.Session(&gorm.Session{NewDB: true}).Model(&ProjectLifecycle{}).Select("project_id").Where("blocked = ?", true)
	return q.Where("id NOT IN (?)", blocked)
}

// LockActiveProject orders a sandbox reservation with BeginLifecycle. Read
// the barrier separately under a lock after waiting for the project row,
// even when capacity checks already established a transaction snapshot.
func (s *Store) LockActiveProject(ctx context.Context, owner, id string) error {
	tx := s.dbFor(ctx)
	if tx.Name() == sqlutil.SQLiteDialect {
		if err := tx.Model(&Project{}).Where("id = ?", id).UpdateColumn("revision", gorm.Expr("revision")).Error; err != nil {
			return err
		}
	}
	hold := clause.Locking{Strength: "UPDATE"}
	var p Project
	if err := tx.Clauses(hold).Select("id", "owner").Take(&p, "id = ?", id).Error; err != nil {
		return err
	}
	if p.ID != id || p.Owner != owner || owner == "" {
		return gorm.ErrRecordNotFound
	}
	var barrier ProjectLifecycle
	if err := tx.Clauses(hold).Select("blocked").Where("project_id = ?", id).Limit(1).Find(&barrier).Error; err != nil {
		return err
	}
	if barrier.Blocked {
		return changed()
	}
	return nil
}

func (s *Store) AllSpaces(ctx context.Context, id string) ([]TaskSpace, error) {
	var rows []TaskSpace
	err := s.dbFor(ctx).Unscoped().Where("project_id = ?", id).Order("id").Find(&rows).Error
	return rows, err
}
func (s *Store) Owned(ctx context.Context, owner, id string) (Project, error) {
	var row Project
	err := s.dbFor(ctx).Where("owner = ? AND id = ?", owner, id).Take(&row).Error
	return row, err
}
func (s *Store) Lifecycle(ctx context.Context, owner, id string) (ProjectLifecycle, error) {
	var row ProjectLifecycle
	err := s.dbFor(ctx).Where("owner = ? AND project_id = ?", owner, id).Limit(1).Find(&row).Error
	return row, err
}
func (s *Store) Archives(ctx context.Context, owner string) ([]ProjectLifecycle, error) {
	var rows []ProjectLifecycle
	err := s.dbFor(ctx).Where("owner = ? AND blocked = ? AND deleted = ?", owner, true, false).Order("updated_at DESC,project_id").Find(&rows).Error
	return rows, err
}
func (s *Store) MemberCount(ctx context.Context, id string) (int, error) {
	var count int64
	err := s.dbFor(ctx).Model(&ProjectMember{}).Where("project_id = ?", id).Count(&count).Error
	return int(count) + 1, err
}

func (s *Store) BeginLifecycle(ctx context.Context, p Project, record *ProjectLifecycle, prior string, check func(context.Context) error) error {
	return s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		if record.Action.IsDeletion() {
			// Refresh mutable revisions under the lock, but never transfer a
			// confirmation across a rename or a change of project identity.
			var current Project
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", p.ID).Take(&current).Error; err != nil {
				return err
			}
			if current.ID != p.ID || current.Owner != p.Owner || current.Name != p.Name || current.RequestID != p.RequestID {
				return changed()
			}
			p.Revision = current.Revision
		}
		result := tx.Model(&Project{}).Where("id = ? AND owner = ? AND revision = ?", p.ID, p.Owner, p.Revision).UpdateColumn("revision", p.Revision+1)
		if err := requireChanged(result, 1); err != nil {
			return err
		}
		now, err := databaseTime(tx)
		if err != nil {
			return err
		}
		var current ProjectLifecycle
		if err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("project_id = ?", p.ID).Limit(1).Find(&current).Error; err != nil {
			return err
		}
		if current.Deleted || current.Operation != prior || current.Pending != (record.Operation == prior) || current.Pending && current.Until > now.UnixMilli() {
			return changed()
		}
		var locked []TaskSpace
		if err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).Unscoped().Where("project_id = ?", p.ID).Order("id").Find(&locked).Error; err != nil {
			return err
		}
		if err = check(database.WithTx(ctx, tx)); err != nil {
			return err
		}
		record.Blocked = true
		record.Pending = true
		record.Failed = false
		record.Until = now.Add(10 * time.Minute).UnixMilli()
		return tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(record).Error
	})
}

// CancelLifecycle restores the previous barrier only before side effects.
// Keep the increased project revision so a stale confirmation cannot replay.
func (s *Store) CancelLifecycle(ctx context.Context, r, previous ProjectLifecycle) error {
	q := s.dbFor(ctx).Model(&ProjectLifecycle{}).Where("project_id = ? AND operation = ? AND lease = ? AND pending = ?", r.ProjectID, r.Operation, r.Lease, true)
	if previous.Operation == "" {
		return requireChanged(q.Delete(&ProjectLifecycle{}), 1)
	}
	return requireChanged(q.Select("*").Updates(&previous), 1)
}

func (s *Store) FinishLifecycle(ctx context.Context, r ProjectLifecycle, failed bool, record func(context.Context) error) error {
	return s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		q := tx.Model(&ProjectLifecycle{}).Where("project_id = ? AND operation = ? AND lease = ? AND pending = ?", r.ProjectID, r.Operation, r.Lease, true)
		r.Pending = failed
		r.Failed = failed
		r.Until = 0
		r.Blocked = failed || r.Action != projectstate.RestoreProject
		r.Deleted = !failed && r.Action.IsDeletion()
		if r.Deleted {
			r.Name = ""
		}
		if err := requireChanged(q.Select("*").Updates(&r), 1); err != nil {
			return err
		}
		if err := record(database.WithTx(ctx, tx)); err != nil {
			return err
		}
		if !r.Deleted {
			return nil
		}
		if err := tx.Unscoped().Where("project_id = ?", r.ProjectID).Delete(&TaskSpace{}).Error; err != nil {
			return err
		}
		if err := tx.Where("project_id = ?", r.ProjectID).Delete(&ProjectMember{}).Error; err != nil {
			return err
		}
		return requireChanged(tx.Where("id = ? AND owner = ?", r.ProjectID, r.Owner).Delete(&Project{}), 1)
	})
}
