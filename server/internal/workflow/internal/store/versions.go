package store

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/workflow/api"
	"gorm.io/gorm"
)

// CreateWithHead writes the workflow and its first revision in the supplied transaction.
func (s *Store) CreateWithHead(head *api.Definition, source api.VersionSource) error {
	head.Version = 1
	head.PublishedVersion = 0
	db := s.db.For(context.Background())
	if err := db.Create((*WorkflowDef)(head)).Error; err != nil {
		return err
	}
	return db.Create(versionRow(head, source, nil, head.UpdatedAt)).Error
}

func versionRow(head *api.Definition, source api.VersionSource, restoredFrom *int, at time.Time) *WorkflowVersion {
	return &WorkflowVersion{
		WorkflowID:   head.ID,
		Version:      head.Version,
		Graph:        head.Graph,
		Name:         head.Name,
		Description:  head.Description,
		NodeCount:    len(head.Graph.Nodes),
		Source:       source,
		RestoredFrom: restoredFrom,
		CreatedAt:    at,
	}
}

// AppendVersion writes the new editable head and revision, then prunes old unpinned revisions.
func (s *Store) AppendVersion(head *api.Definition, source api.VersionSource, restoredFrom *int) error {
	var maxVersion int
	if err := s.db.For(context.Background()).Model(&WorkflowVersion{}).Where("workflow_id = ?", head.ID).
		Select("COALESCE(MAX(version), 0)").Scan(&maxVersion).Error; err != nil {
		return err
	}
	if maxVersion < head.Version {
		maxVersion = head.Version
	}
	head.Version = maxVersion + 1
	if err := s.SaveHead(head); err != nil {
		return err
	}
	if err := s.db.For(context.Background()).Create(versionRow(head, source, restoredFrom, head.UpdatedAt)).Error; err != nil {
		return err
	}
	return s.pruneVersions(head.ID, head.Version)
}

func (s *Store) pruneVersions(workflowID string, head int) error {
	var candidates []int
	db := s.db.For(context.Background())
	if err := db.Model(&WorkflowVersion{}).
		Where("workflow_id = ? AND published_at IS NULL AND version <> ?", workflowID, head).
		Where("version NOT IN (?)", db.Model(&models.Run{}).Select("workflow_version").Where("workflow_id = ?", workflowID)).
		Order("version desc").Pluck("version", &candidates).Error; err != nil {
		return err
	}
	if len(candidates) <= api.MaxUnpinnedWorkflowVersions {
		return nil
	}
	return db.Where("workflow_id = ? AND version IN ?", workflowID, candidates[api.MaxUnpinnedWorkflowVersions:]).
		Delete(&WorkflowVersion{}).Error
}

func (s *Store) Publish(id string, version int, at time.Time) error {
	return s.db.For(context.Background()).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&WorkflowVersion{}).
			Where("workflow_id = ? AND version = ?", id, version).Update("published_at", at)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return api.ErrWorkflowVersionNotFound
		}
		return tx.Model(&WorkflowDef{}).Where("id = ?", id).UpdateColumn("published_version", version).Error
	})
}

func (s *Store) Version(id string, version int) (api.Version, error) {
	var row WorkflowVersion
	err := s.db.For(context.Background()).Where("workflow_id = ? AND version = ?", id, version).First(&row).Error
	return api.Version(row), err
}

func (s *Store) Versions(id string) []api.Version {
	var rows []WorkflowVersion
	s.db.For(context.Background()).Omit("graph").Where("workflow_id = ?", id).Order("version desc").Find(&rows)
	return versions(rows)
}

func (s *Store) PublishedSnapshots(heads []api.Definition) map[string]api.Version {
	out := map[string]api.Version{}
	var query *gorm.DB
	for _, head := range heads {
		if head.ID == "" || head.PublishedVersion <= 0 {
			continue
		}
		if query == nil {
			query = s.db.For(context.Background()).Where("workflow_id = ? AND version = ?", head.ID, head.PublishedVersion)
		} else {
			query = query.Or("workflow_id = ? AND version = ?", head.ID, head.PublishedVersion)
		}
	}
	if query == nil {
		return out
	}
	var snapshots []WorkflowVersion
	if err := query.Find(&snapshots).Error; err != nil {
		return out
	}
	for _, snapshot := range snapshots {
		out[snapshot.WorkflowID] = api.Version(snapshot)
	}
	return out
}

func versions(rows []WorkflowVersion) []api.Version {
	if rows == nil {
		return nil
	}
	result := make([]api.Version, len(rows))
	for i, row := range rows {
		result[i] = api.Version(row)
	}
	return result
}

func (s *Store) FindAgentVersions(pattern string) ([]api.Version, error) {
	var rows []WorkflowVersion
	err := s.db.For(context.Background()).Where("graph LIKE ?", pattern).Find(&rows).Error
	return versions(rows), err
}

func (s *Store) SaveVersion(version *api.Version) error {
	return s.db.For(context.Background()).Save((*WorkflowVersion)(version)).Error
}

func (s *Store) Delete(id string) error {
	return s.db.For(context.Background()).Transaction(func(tx *gorm.DB) error {
		var runIDs []string
		if err := tx.Model(&models.Run{}).Where("workflow_id = ?", id).Pluck("id", &runIDs).Error; err != nil {
			return err
		}
		if len(runIDs) > 0 {
			for _, model := range []any{&models.StateRun{}, &models.RunVariable{}, &models.Artifact{}, &models.Gate{}, &models.ReactConversation{}} {
				if err := tx.Where("run_id IN ?", runIDs).Delete(model).Error; err != nil {
					return err
				}
			}
			if err := tx.Where("workflow_id = ?", id).Delete(&models.Run{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("workflow_id = ?", id).Delete(&WorkflowVersion{}).Error; err != nil {
			return err
		}
		return tx.Delete(&WorkflowDef{}, "id = ?", id).Error
	})
}
