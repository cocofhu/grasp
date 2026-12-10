package app

import (
	"errors"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/workspacechanges/api"
	"github.com/cocofhu/grasp/internal/workspacechanges/internal/store"
	"gorm.io/gorm"
)

func archiveError(err error) error {
	switch {
	case err == nil, errors.Is(err, api.ErrUnavailable):
		return err
	case errors.Is(err, gorm.ErrRecordNotFound):
		return apperr.Wrap(err, http.StatusNotFound, apperr.WorkspaceChangeNotFound, "workspace change not found", nil)
	default:
		return apperr.Wrap(err, http.StatusServiceUnavailable, apperr.WorkspaceChangesUnavailable, "workspace changes unavailable", nil)
	}
}

func snapshotView(row *store.WorkspaceChangeSnapshot) *api.Snapshot {
	if row == nil {
		return nil
	}
	view := &api.Snapshot{
		ID: row.ID, Workspace: row.Workspace, NodeID: row.NodeID, Iteration: row.Iteration,
		TurnID: row.TurnID, Interrupted: row.Interrupted, CapturedAt: row.CapturedAt,
	}
	if row.Repos != nil {
		view.Repos = make([]api.RepositoryDiff, len(row.Repos))
		for i, repo := range row.Repos {
			view.Repos[i] = api.RepositoryDiff{
				Name: repo.Name, Directory: repo.Directory, Branch: repo.Branch, BaseBranch: repo.BaseBranch,
				BaseSHA: repo.BaseSHA, HeadSHA: repo.HeadSHA, From: repo.From, To: repo.To,
				Unavailable: repo.Unavailable, Added: repo.Added, Deleted: repo.Deleted, FileCount: repo.FileCount,
				Files: changedPaths(repo.Files),
			}
		}
	}
	return view
}

func changedPaths(paths []store.WorkspaceChangePath) []api.ChangedPath {
	if paths == nil {
		return nil
	}
	files := make([]api.ChangedPath, len(paths))
	for i, file := range paths {
		files[i] = api.ChangedPath{
			ID: file.ID, Path: file.Path, PreviousPath: file.PreviousPath, Status: string(file.Status),
			Added: file.Added, Deleted: file.Deleted,
			HasPatch: file.HasPatch, HasBefore: file.HasBefore, HasAfter: file.HasAfter,
		}
	}
	return files
}
