package app

import (
	"context"
	"errors"

	"gorm.io/gorm"

	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	"github.com/cocofhu/grasp/plugins/workspace-changes/internal/store"
)

func (s *Service) List(ctx context.Context, scope changesapi.Scope, workspace string) (changesapi.View, error) {
	if len(scope.Repos) == 0 {
		return changesapi.View{Status: changesapi.ViewNoRepositories}, nil
	}
	view := changesapi.View{Status: changesapi.ViewUnavailable}
	query := s.comparisons(s.db.For(ctx).WithContext(ctx), scope, workspace)
	snapshot, err := selectLatest(query)
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		view.Status = changesapi.ViewReady
		view.Snapshot = snapshotView(snapshot)
		return view, archiveError(err)
	}
	var baseline store.WorkspaceChangeBaseline
	err = s.scoped(s.db.For(ctx).WithContext(ctx), scope).Take(&baseline).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return view, archiveError(err)
	}
	if len(baseline.Trees) > 0 {
		view.Status = changesapi.ViewPending
	}
	return view, nil
}

func (s *Service) File(ctx context.Context, spaceID, snapshotID, fileID string) (changesapi.File, error) {
	var snapshot store.WorkspaceChangeSnapshot
	err := s.db.For(ctx).WithContext(ctx).Take(&snapshot, "id = ? AND space_id = ?", snapshotID, spaceID).Error
	if err != nil {
		return changesapi.File{}, archiveError(err)
	}
	for _, repo := range snapshot.Repos {
		for _, path := range repo.Files {
			if path.ID == fileID {
				file, err := s.file(ctx, snapshotID, path)
				return file, archiveError(err)
			}
		}
	}
	return changesapi.File{}, archiveError(gorm.ErrRecordNotFound)
}

func (s *Service) file(ctx context.Context, id string, path store.WorkspaceChangePath) (changesapi.File, error) {
	if !path.HasPatch && !path.HasBefore && !path.HasAfter {
		return changesapi.File{}, nil
	}
	var content store.WorkspaceChangeContent
	if err := s.db.For(ctx).WithContext(ctx).Take(&content, "snapshot_id = ? AND file_id = ?", id, path.ID).Error; err != nil {
		return changesapi.File{}, err
	}
	file := changesapi.File{}
	if path.HasPatch {
		value := string(content.Patch)
		file.Patch = &value
	}
	if path.HasBefore {
		value := string(content.Before)
		file.Before = &value
	}
	if path.HasAfter {
		value := string(content.After)
		file.After = &value
	}
	return file, nil
}

func (s *Service) comparisons(db *gorm.DB, scope changesapi.Scope, workspace string) *gorm.DB {
	query := s.scoped(db.Model(&store.WorkspaceChangeSnapshot{}), scope)
	if workspace != "" {
		query = query.Where("workspace = ?", workspace)
	}
	return query
}

func selectLatest(query *gorm.DB) (*store.WorkspaceChangeSnapshot, error) {
	var snapshot store.WorkspaceChangeSnapshot
	if err := query.Order("revision DESC, id DESC").Take(&snapshot).Error; err != nil {
		return nil, err
	}
	return &snapshot, nil
}

func (s *Service) prune(tx *gorm.DB, scope changesapi.Scope) error {
	var ids []string
	// Keep the immediately previous review readable during a refresh in
	// another tab. Everything older in this scope can be reclaimed.
	err := s.comparisons(tx, scope, scope.Workspace).
		Order("revision DESC, id DESC").Pluck("id", &ids).Error
	if err != nil || len(ids) <= 2 {
		return err
	}
	ids = ids[2:]
	if err := tx.Where("snapshot_id IN ?", ids).Delete(&store.WorkspaceChangeContent{}).Error; err != nil {
		return err
	}
	if err := tx.Where("id IN ?", ids).Delete(&store.WorkspaceChangeSnapshot{}).Error; err != nil {
		return err
	}
	return retireArchives(tx, ids)
}
