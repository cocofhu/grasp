package app

import (
	"errors"
	"net/http"

	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	workspacechangescodes "github.com/cocofhu/grasp/plugins/workspace-changes/api/errcodes"
	"github.com/cocofhu/grasp/plugins/workspace-changes/internal/store"
)

func archiveError(err error) error {
	switch {
	case err == nil, errors.Is(err, changesapi.ErrUnavailable):
		return err
	case errors.Is(err, gorm.ErrRecordNotFound):
		return apperr.Wrap(err, http.StatusNotFound, workspacechangescodes.WorkspaceChangeNotFound, "workspace change not found", nil)
	default:
		return apperr.Wrap(err, http.StatusServiceUnavailable, workspacechangescodes.WorkspaceChangesUnavailable, "workspace changes unavailable", nil)
	}
}

func snapshotView(row *store.WorkspaceChangeSnapshot) *changesapi.Snapshot {
	if row == nil {
		return nil
	}
	view := &changesapi.Snapshot{
		ID: row.ID, Workspace: row.Workspace, CapturedAt: row.CapturedAt,
	}
	if row.Repos != nil {
		view.Repos = make([]changesapi.RepositoryDiff, len(row.Repos))
		for i, repo := range row.Repos {
			view.Repos[i] = changesapi.RepositoryDiff{
				Name: repo.Name, Directory: repo.Directory, Branch: repo.Branch, BaseBranch: repo.BaseBranch,
				BaseSHA: repo.BaseSHA, HeadSHA: repo.HeadSHA, From: repo.From, To: repo.To,
				Unavailable: repo.Unavailable, Added: repo.Added, Deleted: repo.Deleted, FileCount: repo.FileCount,
				Files: changedPaths(repo.Files),
			}
		}
	}
	return view
}

func changedPaths(paths []store.WorkspaceChangePath) []changesapi.ChangedPath {
	if paths == nil {
		return nil
	}
	files := make([]changesapi.ChangedPath, len(paths))
	for i, file := range paths {
		files[i] = changesapi.ChangedPath{
			ID: file.ID, Path: file.Path, PreviousPath: file.PreviousPath, Status: string(file.Status),
			Added: file.Added, Deleted: file.Deleted,
			HasPatch: file.HasPatch, HasBefore: file.HasBefore, HasAfter: file.HasAfter,
		}
	}
	return files
}
