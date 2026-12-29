package store

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/membership"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

// ProjectMember only represents grants. Ownership stays on the original project.
type ProjectMember struct {
	ProjectID string          `gorm:"primaryKey;size:36"`
	Username  string          `gorm:"primaryKey;size:191;index"`
	Role      membership.Role `gorm:"size:16;not null"`
	CreatedAt time.Time
}

type SharedProject struct {
	Project
	Execution bool
}

func (s *Store) Shared(ctx context.Context, actor string, executing bool) ([]SharedProject, error) {
	db := s.dbFor(ctx)
	var grants []ProjectMember
	if err := db.Select("project_id", "username", "role").Where("username = ?", actor).Find(&grants).Error; err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(grants))
	access := make(map[string]bool, len(grants))
	for _, grant := range grants {
		// Account names are case-sensitive even on case-insensitive databases.
		if grant.Username == actor && grant.Role != membership.NoGrant && (!executing || grant.Role.Executable()) {
			access[grant.ProjectID] = grant.Role.Executable()
			ids = append(ids, grant.ProjectID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	var rows []Project
	err := activeProjects(db.Model(&Project{})).Omit("SetupScripts", "Repos").Where("id IN ?", ids).Order("name, id").Find(&rows).Error
	result := make([]SharedProject, 0, len(rows))
	for _, p := range rows {
		if run, ok := access[p.ID]; ok && p.Owner != actor {
			result = append(result, SharedProject{Project: p, Execution: run})
		}
	}
	return result, err
}

func (s *Store) CollaborativeIDs(ctx context.Context, ids []string) (map[string]bool, error) {
	out := make(map[string]bool)
	if len(ids) == 0 {
		return out, nil
	}
	var enabled []string
	err := s.dbFor(ctx).Model(&ProjectMember{}).Where("project_id IN ? AND role IN ?", ids,
		[]membership.Role{membership.ExecutingAdmin, membership.ExecutingDeveloper}).
		Distinct().Pluck("project_id", &enabled).Error
	for _, id := range enabled {
		out[id] = true
	}
	return out, err
}

func (s *Store) ReadRoster(ctx context.Context, actor, id string) (membership.Roster, error) {
	return loadRoster(s.dbFor(ctx), actor, id, false)
}

func loadRoster(tx *gorm.DB, actor, id string, lock bool) (membership.Roster, error) {
	var out membership.Roster
	var p Project
	q := activeProjects(tx.Model(&Project{})).Select("id", "owner", "revision", "created_at")
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := q.Take(&p, "id = ?", id).Error; err != nil {
		return out, err
	}
	var rows []ProjectMember
	if err := tx.Where("project_id = ?", id).Order("created_at, username").Find(&rows).Error; err != nil {
		return out, err
	}
	out = membership.Roster{Actor: actor, Revision: p.Revision, Members: []membership.Member{{Username: p.Owner, Role: membership.Owner, JoinedAt: p.CreatedAt}}}
	if p.Owner == actor {
		out.Role = membership.Owner
	}
	for _, m := range rows {
		if m.Username == actor {
			out.Role = m.Role.Base()
		}
		out.Members = append(out.Members, membership.Member{Username: m.Username, Role: m.Role.Base(), Execution: m.Role.Executable(), JoinedAt: m.CreatedAt})
	}
	if out.Role == membership.NoGrant || actor == "" {
		return out, gorm.ErrRecordNotFound
	}
	return out, nil
}

// EditRoster serializes authorization, auditing and updates on the project row.
func (s *Store) EditRoster(ctx context.Context, actor, id string, edit func(context.Context, membership.Roster) (*membership.Change, error)) error {
	return s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		out, err := loadRoster(tx, actor, id, true)
		if err != nil {
			return err
		}
		p := Project{ID: id, Owner: out.Members[0].Username, Revision: out.Revision}
		change, err := edit(database.WithTx(ctx, tx), out)
		if err != nil || change == nil {
			return err
		}
		result := projectRevision(tx, &p).UpdateColumn("revision", p.Revision+1)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return changed()
		}
		if change.Remove {
			return tx.Where("project_id = ? AND username = ?", id, change.Username).Delete(&ProjectMember{}).Error
		}
		m := ProjectMember{ProjectID: id, Username: change.Username, Role: change.Grant()}
		return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "project_id"}, {Name: "username"}}, DoUpdates: clause.AssignmentColumns([]string{"role"})}).Create(&m).Error
	})
}
