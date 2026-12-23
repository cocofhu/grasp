package store

import (
	"context"
	"encoding/json"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

// LockHandoffProject pairs a direct handoff with the project update in AddSpace.
// On SQLite the following LockSessionSpace takes the database writer lock.
func (s *Store) LockHandoffProject(ctx context.Context, projectID string) error {
	db := s.dbFor(ctx)
	if db.Name() == string(config.DatabaseDriverSQLite) {
		return nil
	}
	return db.Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ?", projectID).Take(&Project{}).Error
}

// LockSessionSpace serializes session publication with workspace removal.
// SQLite ignores FOR UPDATE, so reserve its writer before reading the row.
func (s *Store) LockSessionSpace(ctx context.Context, projectID, id string) (TaskSpace, error) {
	return lockTaskSpace(s.dbFor(ctx), projectID, id)
}

func lockTaskSpace(db *gorm.DB, projectID, id string) (TaskSpace, error) {
	if db.Name() == string(config.DatabaseDriverSQLite) {
		if err := db.Model(&TaskSpace{}).Where("project_id = ? AND id = ?", projectID, id).
			UpdateColumn("revision", gorm.Expr("revision")).Error; err != nil {
			return TaskSpace{}, err
		}
	}
	var row TaskSpace
	err := db.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("project_id = ? AND id = ?", projectID, id).Take(&row).Error
	return row, err
}

func requireChanged(result *gorm.DB, count int) error {
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != int64(count) {
		return changed()
	}
	return nil
}

// pruneCatalog keeps the original clone descriptors and ordering for every
// repository still selected anywhere, including unfinished checkouts.
func pruneCatalog(tx *gorm.DB, project Project) (Project, error) {
	var spaces []TaskSpace
	if err := tx.Select("repos").Where("project_id = ?", project.ID).Find(&spaces).Error; err != nil {
		return Project{}, err
	}
	used := make(map[string]bool)
	for _, space := range spaces {
		for _, repo := range space.Repos {
			used[repo.RepositoryID] = true
		}
	}
	repos := make([]reporef.SessionRepo, 0, len(project.Repos))
	scripts := make(map[string]string)
	for _, repo := range project.Repos {
		if used[repo.RepositoryID] {
			repo.Position = len(repos)
			repos = append(repos, repo)
			if script := project.SetupScripts[repo.RepositoryID]; script != "" {
				scripts[repo.RepositoryID] = script
			}
		}
	}
	next := project
	next.Repos, next.SetupScripts, next.Revision = repos, scripts, project.Revision+1
	change := tx.Model(&Project{}).Where("id = ? AND owner = ? AND revision = ?", project.ID, project.Owner, project.Revision).
		Select("Repos", "SetupScripts", "Revision").Updates(&next)
	return next, requireChanged(change, 1)
}

// SaveSelection releases references to excluded members together with
// recording the remaining members. Publish the new revisions only on commit.
func (s *Store) SaveSelection(ctx context.Context, project *Project, t *TaskSpace) error {
	var updated Project
	next := *t
	err := s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		if err := saveProgress(available(tx), &next); err != nil {
			return err
		}
		var err error
		updated, err = pruneCatalog(tx, *project)
		return err
	})
	if err == nil {
		*project, t.Revision = updated, next.Revision
	}
	return err
}

// The removal reservation is the last write to a workspace's members.
// Keep the original clone location in its private receipt even after the
// public selection and Git credentials are released. TaskSpace still decodes
// the public fields for retries and for snapshots of an old source.
type retainedRepo struct {
	api.Repo
	Origin string `json:"origin,omitempty"`
}

type retainedSpace struct {
	ID    string
	Repos []retainedRepo `gorm:"serializer:json"`
}

func removalReceipt(space TaskSpace, origins map[string]string) (string, error) {
	members := make([]retainedRepo, len(space.Repos))
	for i, member := range space.Repos {
		members[i].Repo = member
		if member.Ready {
			members[i].Origin = origins[member.RepositoryID]
		}
	}
	raw, err := json.Marshal(members)
	return string(raw), err
}

// BeginRemoval fences checkout changes and the creation of isolated copies
// before any destructive I/O. Recheck sessions after locking every space so
// a concurrent admission rolls back the entire reservation, including revisions.
func (s *Store) BeginRemoval(ctx context.Context, project *Project, spaces []TaskSpace, plan string, recheck func(context.Context) error) error {
	err := s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		change := tx.Model(&Project{}).Where("id = ? AND owner = ? AND revision = ?", project.ID, project.Owner, project.Revision).
			Update("revision", project.Revision+1)
		if err := requireChanged(change, 1); err != nil {
			return err
		}
		origins := make(map[string]string, len(project.Repos))
		for _, base := range project.Repos {
			origins[base.RepositoryID] = base.RepoURL
		}
		for _, space := range spaces {
			receipt, err := removalReceipt(space, origins)
			if err != nil {
				return err
			}
			change := available(tx).Model(&TaskSpace{}).
				Where("project_id = ? AND id = ? AND revision = ? AND removal_id = ?", project.ID, space.ID, space.Revision, "").
				Updates(map[string]any{"removal_id": plan, "revision": space.Revision + 1, "repos": receipt})
			if err := requireChanged(change, 1); err != nil {
				return err
			}
		}
		return recheck(database.WithTx(ctx, tx))
	})
	if err == nil {
		project.Revision++
	}
	return err
}

// FinishRemoval atomically removes the selected rows from normal queries,
// preserves the task membership of surviving copies and releases unused repositories.
func (s *Store) FinishRemoval(ctx context.Context, project *Project, ids []string, plan string) error {
	var updated Project
	err := s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		remove := tx.Where("project_id = ? AND id IN ? AND id <> ? AND removal_id = ?", project.ID, ids, project.DefaultSpaceID, plan).
			Delete(&TaskSpace{})
		if err := requireChanged(remove, len(ids)); err != nil {
			return err
		}
		var err error
		updated, err = pruneCatalog(tx, *project)
		return err
	})
	if err == nil {
		*project = updated
	}
	return err
}
