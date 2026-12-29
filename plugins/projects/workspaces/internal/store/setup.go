package store

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

// SaveSetupConfig fences simultaneous Git catalog changes on other replicas.
func (s *Store) SaveSetupConfig(ctx context.Context, project *Project, record func(context.Context) error) error {
	err := s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		change := projectRevision(tx, project).
			Select("SetupScripts", "Revision").Updates(&Project{SetupScripts: project.SetupScripts, Revision: project.Revision + 1})
		if change.Error != nil {
			return change.Error
		}
		if change.RowsAffected != 1 {
			return changed()
		}
		return record(database.WithTx(ctx, tx))
	})
	if err == nil {
		project.Revision++
	}
	return err
}

// UpdateSetup serializes per-repository transitions with checkout publication.
// A live checkout owns the revision until its receipt is committed. It will
// merge the latest setup states of previously ready members under this lock.
func (s *Store) UpdateSetup(ctx context.Context, projectID, spaceID string, change func(*TaskSpace, time.Time) error) error {
	return s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := lockTaskSpace(tx, projectID, spaceID)
		if err != nil {
			return err
		}
		if current.RemovalID != "" {
			return changed()
		}
		now, err := databaseTime(tx)
		if err != nil {
			return err
		}
		if err := change(&current, now); err != nil {
			return err
		}
		if current.CheckoutUntil <= now.Unix() {
			return saveProgress(tx, &current)
		}
		return requireChanged(tx.Model(&current).Select("Repos", "QueuedScripts").Updates(&current), 1)
	})
}

// SaveSetup snapshots the current script in the same transaction that
// publishes an explicit retry. Checkout follows the same lock order.
func (s *Store) SaveSetup(ctx context.Context, t *TaskSpace, id string) error {
	return s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		if err := pinSetup(tx, t, id); err != nil {
			return err
		}
		return saveProgress(available(tx), t)
	})
}

// Only the repository just populated can acquire a new script. Commands
// already queued for siblings keep their original snapshot.
func pinSetup(tx *gorm.DB, space *TaskSpace, id string) error {
	for i := range space.Repos {
		repo := &space.Repos[i]
		if repo.RepositoryID != id || repo.Setup == nil || repo.Setup.State != api.SetupSucceeded {
			continue
		}
		var current Project
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("setup_scripts").Take(&current, "id = ?", space.ProjectID).Error; err != nil {
			return err
		}
		if script := current.SetupScripts[id]; script != "" {
			if space.QueuedScripts == nil {
				space.QueuedScripts = make(map[string]string)
			}
			space.QueuedScripts[id] = script
			repo.Setup.State = api.SetupQueued
			repo.Setup.StartedAt = time.Time{}
		} else if repo.Setup.Copied == 0 {
			repo.Setup = nil
		}
		break
	}
	// Stamp the population result and newly queued or refreshed jobs on the same clock.
	var now time.Time
	for _, r := range space.Repos {
		if r.Setup == nil || !r.Setup.StartedAt.IsZero() || r.RepositoryID != id && r.Setup.State != api.SetupQueued {
			continue
		}
		if now.IsZero() {
			var err error
			now, err = databaseTime(tx)
			if err != nil {
				return err
			}
		}
		r.Setup.StartedAt = now
	}
	return nil
}
