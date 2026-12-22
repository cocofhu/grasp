package store

import (
	"context"
	"time"

	"gorm.io/gorm"
)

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
func (s *Store) UpdateSetup(ctx context.Context, projectID, spaceID string, change func(*TaskSpace) error) error {
	return s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := lockTaskSpace(tx, projectID, spaceID)
		if err != nil {
			return err
		}
		if current.RemovalID != "" {
			return changed()
		}
		if err := change(&current); err != nil {
			return err
		}
		if current.CheckoutUntil <= time.Now().Unix() {
			return saveProgress(tx, &current)
		}
		return requireChanged(tx.Model(&current).Select("Repos", "QueuedScripts").Updates(&current), 1)
	})
}
