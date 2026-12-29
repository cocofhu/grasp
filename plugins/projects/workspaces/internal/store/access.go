package store

import (
	"context"

	"gorm.io/gorm"
)

// ownedProjects is the exact ownership predicate. Request keys and conditional
// writes must keep this restriction even if list visibility expands.
func ownedProjects(db *gorm.DB, owner string) *gorm.DB {
	return activeProjects(db.Model(&Project{})).Where("owner = ?", owner)
}

// ownedBy applies the same rule when a catalog check has to scan all owners.
func (p *Project) ownedBy(actor string) bool {
	return p.Owner == actor
}

func (s *Store) Projects(ctx context.Context, actor string) ([]Project, error) {
	var rows []Project
	err := ownedProjects(s.dbFor(ctx), actor).Order("created_at DESC, id").Find(&rows).Error
	return rows, err
}

func (s *Store) Project(ctx context.Context, actor, projectID string) (Project, error) {
	var row Project
	err := ownedProjects(s.dbFor(ctx), actor).Where("id = ?", projectID).Take(&row).Error
	return row, err
}

func projectRequest(db *gorm.DB, owner, requestID string) *gorm.DB {
	return ownedProjects(db, owner).Where("request_id = ?", requestID)
}

func (s *Store) Existing(ctx context.Context, owner, requestID string) (Project, bool, error) {
	var row Project
	r := projectRequest(s.dbFor(ctx), owner, requestID).Limit(1).Find(&row)
	return row, r.RowsAffected == 1, r.Error
}

// Use the owner from the resolved row and the caller's transaction. Catalog
// leases have their own deadline while project edits also check the revision.
func boundProject(db *gorm.DB, project *Project) *gorm.DB {
	return ownedProjects(db, project.Owner).Where("id = ?", project.ID)
}

func projectRevision(db *gorm.DB, project *Project) *gorm.DB {
	return boundProject(db, project).Where("revision = ?", project.Revision)
}
