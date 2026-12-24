package store

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/storage/sqlutil"
)

// SetupTime uses the same clock for every controller, including after lock waits.
func (s *Store) SetupTime(ctx context.Context) (time.Time, error) {
	return setupTime(s.dbFor(ctx))
}

func setupTime(tx *gorm.DB) (time.Time, error) {
	var millis int64
	if err := tx.Raw("SELECT " + sqlutil.ClockMillis(tx)).Scan(&millis).Error; err != nil {
		return time.Time{}, err
	}
	return time.UnixMilli(millis).UTC(), nil
}

// SaveSetupConfig fences simultaneous Git catalog changes on other replicas.
func (s *Store) SaveSetupConfig(ctx context.Context, project *Project) error {
	change := s.dbFor(ctx).Model(&Project{}).
		Where("id = ? AND owner = ? AND revision = ?", project.ID, project.Owner, project.Revision).
		Select("SetupScripts", "Revision").Updates(&Project{SetupScripts: project.SetupScripts, Revision: project.Revision + 1})
	if change.Error != nil {
		return change.Error
	}
	if change.RowsAffected != 1 {
		return changed()
	}
	project.Revision++
	return nil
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
		now, err := setupTime(tx)
		if err != nil {
			return err
		}
		if err := change(&current, now); err != nil {
			return err
		}
		if current.CheckoutUntil <= time.Now().Unix() {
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
	// Only newly queued or deliberately refreshed jobs have a zero timestamp.
	var now time.Time
	for _, r := range space.Repos {
		if r.Setup == nil || r.Setup.State != api.SetupQueued || !r.Setup.StartedAt.IsZero() {
			continue
		}
		if now.IsZero() {
			var err error
			now, err = setupTime(tx)
			if err != nil {
				return err
			}
		}
		r.Setup.StartedAt = now
	}
	return nil
}
