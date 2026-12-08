package app

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/internal/workspacechanges/api"
	"github.com/cocofhu/grasp/internal/workspacechanges/internal/store"
	"gorm.io/gorm"
)

func (s *Service) List(ctx context.Context, scope api.Scope, workspace, turnID string, turn bool) (api.View, error) {
	if len(scope.Repos) == 0 {
		return api.View{Status: api.ViewNoRepositories}, nil
	}
	view := api.View{Status: api.ViewUnavailable}
	var err error
	if !turn {
		view.Workspaces, err = s.workspaces(ctx, scope)
		if err != nil {
			return view, archiveError(err)
		}
		// A node selection only picks a default worktree. The summary then
		// tracks that worktree, even when another node shares it.
		for _, choice := range view.Workspaces {
			if workspace == "" && choice.NodeID == scope.NodeID {
				workspace = choice.ID
			}
		}
		scope.NodeID = ""
		scope.Iteration = 0
	}
	query := s.comparisons(s.db.For(ctx).WithContext(ctx), scope, workspace, turn, scope.NodeID, scope.Iteration)
	if turnID != "" {
		query = query.Where("turn_id = ?", turnID)
	}
	snapshot, err := selectLatest(query)
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		view.Status = api.ViewReady
		view.Snapshot = snapshotView(snapshot)
		return view, archiveError(err)
	}
	if turn {
		return view, nil
	}
	var baseline store.WorkspaceChangeBaseline
	err = s.scoped(s.db.For(ctx).WithContext(ctx), scope).Take(&baseline).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return view, archiveError(err)
	}
	if len(baseline.Trees) > 0 {
		view.Status = api.ViewPending
	}
	return view, nil
}

func (s *Service) File(ctx context.Context, kind api.OwnerKind, ownerID, snapshotID, fileID string) (api.File, error) {
	var snapshot store.WorkspaceChangeSnapshot
	err := s.db.For(ctx).WithContext(ctx).Take(&snapshot, "id = ? AND owner_kind = ? AND owner_id = ?", snapshotID, kind, ownerID).Error
	if err != nil {
		return api.File{}, archiveError(err)
	}
	for _, repo := range snapshot.Repos {
		for _, path := range repo.Files {
			if path.ID == fileID {
				file, err := s.file(ctx, snapshotID, path)
				return file, archiveError(err)
			}
		}
	}
	return api.File{}, archiveError(gorm.ErrRecordNotFound)
}

func (s *Service) file(ctx context.Context, id string, path store.WorkspaceChangePath) (api.File, error) {
	if !path.HasPatch && !path.HasBefore && !path.HasAfter {
		return api.File{}, nil
	}
	var content store.WorkspaceChangeContent
	if err := s.db.For(ctx).WithContext(ctx).Take(&content, "snapshot_id = ? AND file_id = ?", id, path.ID).Error; err != nil {
		return api.File{}, err
	}
	file := api.File{}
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

func (s *Service) workspaces(ctx context.Context, scope api.Scope) ([]api.Workspace, error) {
	var entries []api.Workspace
	err := s.scoped(s.db.For(ctx).WithContext(ctx).Model(&store.WorkspaceChangeSnapshot{}), scope).
		Where("turn_id = ''").Select("workspace AS id, node_id, captured_at").
		Order("captured_at DESC, id DESC").Scan(&entries).Error
	seen := make(map[string]bool)
	out := make([]api.Workspace, 0)
	for _, entry := range entries {
		if !seen[entry.ID] {
			out = append(out, entry)
			seen[entry.ID] = true
		}
	}
	return out, err
}

func (s *Service) comparisons(db *gorm.DB, scope api.Scope, workspace string, turn bool, nodeID string, iteration int) *gorm.DB {
	query := s.scoped(db.Model(&store.WorkspaceChangeSnapshot{}), scope)
	if workspace != "" {
		query = query.Where("workspace = ?", workspace)
	}
	if turn {
		query = query.Where("turn_id <> '' AND node_id = ? AND iteration = ?", nodeID, iteration)
	} else {
		query = query.Where("turn_id = ''")
	}
	return query
}

func (s *Service) latest(ctx context.Context, scope api.Scope, workspace string, turn bool, nodeID string, iteration int) (*store.WorkspaceChangeSnapshot, error) {
	return selectLatest(s.comparisons(s.db.For(ctx).WithContext(ctx), scope, workspace, turn, nodeID, iteration))
}

func selectLatest(query *gorm.DB) (*store.WorkspaceChangeSnapshot, error) {
	var snapshot store.WorkspaceChangeSnapshot
	if err := query.Order("captured_at DESC, id DESC").Take(&snapshot).Error; err != nil {
		return nil, err
	}
	return &snapshot, nil
}

func (s *Service) prune(tx *gorm.DB, scope api.Scope, turn bool) error {
	workspace := scope.Workspace
	if turn {
		workspace = "" // the dialogue follows the turn across sandbox recovery
	}
	var ids []string
	// Keep the immediately previous review readable during a refresh in
	// another tab. Everything older in this scope can be reclaimed.
	err := s.comparisons(tx, scope, workspace, turn, scope.NodeID, scope.Iteration).
		Order("captured_at DESC, id DESC").Pluck("id", &ids).Error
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

// deleteOwner is called by the owner's delete transaction so no archive is
// left independently addressable.
func deleteOwner(tx *gorm.DB, lockOwner func(*gorm.DB, string) error, kind api.OwnerKind, id string) error {
	if err := lockOwner(tx, id); err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	var snapshotIDs, baselineIDs []string
	const owner = "owner_kind = ? AND owner_id = ?"
	if err := tx.Model(&store.WorkspaceChangeSnapshot{}).Where(owner, kind, id).Pluck("id", &snapshotIDs).Error; err != nil {
		return err
	}
	if err := tx.Model(&store.WorkspaceChangeBaseline{}).Where(owner, kind, id).Where("archive_id <> ''").Pluck("archive_id", &baselineIDs).Error; err != nil {
		return err
	}
	subquery := tx.Model(&store.WorkspaceChangeSnapshot{}).Select("id").Where(owner, kind, id)
	if err := tx.Where("snapshot_id IN (?)", subquery).Delete(&store.WorkspaceChangeContent{}).Error; err != nil {
		return err
	}
	if err := tx.Where(owner, kind, id).Delete(&store.WorkspaceChangeSnapshot{}).Error; err != nil {
		return err
	}
	if err := tx.Where(owner, kind, id).Delete(&store.WorkspaceChangeBaseline{}).Error; err != nil {
		return err
	}
	return retireArchives(tx, append(snapshotIDs, baselineIDs...))
}
