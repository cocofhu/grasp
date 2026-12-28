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

func (s *Store) Shared(ctx context.Context, actor string) ([]Project, error) {
	db := s.dbFor(ctx)
	ids := db.Model(&ProjectMember{}).Select("project_id").Where("username = ?", actor)
	var rows []Project
	err := activeProjects(db.Model(&Project{})).Omit("SetupScripts", "Repos").Where("id IN (?)", ids).Order("name, id").Find(&rows).Error
	return rows, err
}

// Roster reads the grants under the same project lock used to serialize edits.
func (s *Store) Roster(ctx context.Context, actor, id string, edit func(context.Context, membership.Roster) (*membership.Change, error)) (membership.Roster, error) {
	var out membership.Roster
	err := s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		var p Project
		if err := activeProjects(tx.Model(&Project{})).Select("id", "owner", "revision", "created_at").Clauses(clause.Locking{Strength: "UPDATE"}).Take(&p, "id = ?", id).Error; err != nil {
			return err
		}
		var rows []ProjectMember
		if err := tx.Where("project_id = ?", id).Order("created_at, username").Find(&rows).Error; err != nil {
			return err
		}
		out = membership.Roster{Actor: actor, Revision: p.Revision, Members: []membership.Member{{Username: p.Owner, Role: membership.Owner, JoinedAt: p.CreatedAt}}}
		if p.Owner == actor {
			out.Role = membership.Owner
		}
		for _, m := range rows {
			if m.Username == actor {
				out.Role = m.Role
			}
			out.Members = append(out.Members, membership.Member{Username: m.Username, Role: m.Role, JoinedAt: m.CreatedAt})
		}
		if out.Role == membership.NoGrant || actor == "" {
			return gorm.ErrRecordNotFound
		}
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
		m := ProjectMember{ProjectID: id, Username: change.Username, Role: change.Role}
		return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "project_id"}, {Name: "username"}}, DoUpdates: clause.AssignmentColumns([]string{"role"})}).Create(&m).Error
	})
	return out, err
}
