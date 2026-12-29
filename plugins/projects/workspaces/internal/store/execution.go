package store

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/plugins/storage/sqlutil"
)

// ExecutionProject binds a fresh grant to the active project's original owner.
// Admission locks the project before the workspace, matching lifecycle changes.
func (s *Store) ExecutionProject(ctx context.Context, actor, id string, lock, full bool) (Project, error) {
	db := s.dbFor(ctx)
	projects := activeProjects(db.Model(&Project{}))
	members := db.Model(&ProjectMember{})
	if lock {
		if db.Name() == sqlutil.SQLiteDialect {
			if err := db.Model(&Project{}).Where("id = ?", id).UpdateColumn("revision", gorm.Expr("revision")).Error; err != nil {
				return Project{}, err
			}
		} else {
			hold := clause.Locking{Strength: "UPDATE"}
			projects = projects.Clauses(hold)
			members = members.Clauses(hold)
		}
	}
	if !full {
		projects = projects.Select("id", "owner")
	}
	var p Project
	if err := projects.Where("id = ?", id).Take(&p).Error; err != nil {
		return Project{}, err
	}
	if p.ID != id || p.Owner == "" {
		return Project{}, gorm.ErrRecordNotFound
	}
	if p.Owner == actor {
		return p, nil
	}
	var grant ProjectMember
	if err := members.Where("project_id = ? AND username = ?", id, actor).Take(&grant).Error; err != nil {
		return Project{}, err
	}
	if grant.ProjectID != id || grant.Username != actor || !grant.Role.Executable() {
		return Project{}, gorm.ErrRecordNotFound
	}
	return p, nil
}
