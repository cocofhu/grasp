package store

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	projectscodes "github.com/cocofhu/grasp/plugins/projects/api/errcodes"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
)

// CheckRepositoryRemoval runs while the caller holds the catalog lock. Project.Repos
// is the union of the project baseline and all task selections, including partial
// checkouts. Workspace names are private even though repositories are shared.
func (s *Store) CheckRepositoryRemoval(ctx context.Context, repositoryID, user string) error {
	var matches []string
	var projects []Project
	used := false
	err := s.dbFor(ctx).Select("id", "owner", "repos").FindInBatches(&projects, 128, func(_ *gorm.DB, _ int) error {
		for _, project := range projects {
			if !slices.ContainsFunc(project.Repos, func(r reporef.SessionRepo) bool { return r.RepositoryID == repositoryID }) {
				continue
			}
			used = true
			if project.ownedBy(user) {
				matches = append(matches, project.ID)
			}
		}
		return nil
	}).Error
	if err != nil || !used {
		return err
	}

	var names []string
	if len(matches) > 0 {
		spaces, err := s.Spaces(ctx, matches)
		if err != nil {
			return err
		}
		byID := make(map[string]TaskSpace, len(spaces))
		for _, space := range spaces {
			byID[space.ID] = space
		}
		for _, space := range spaces {
			for _, repo := range space.Repos {
				if repo.RepositoryID == repositoryID {
					names = append(names, locationName(byID, space))
					break
				}
			}
		}
	}
	return apperr.New(http.StatusConflict, projectscodes.RepositoryInUse, "repository is used by a workspace",
		map[string]any{"locations": strings.Join(names, ", ")})
}

func locationName(spaces map[string]TaskSpace, space TaskSpace) string {
	var project, task string
	for _, other := range spaces {
		if other.ProjectID != space.ProjectID || other.ID == space.ID {
			continue
		}
		if other.RequestID == DefaultRequest {
			project = other.Name
		} else if other.TaskID == space.TaskID && other.Kind == workspaceapi.WorkspaceDefault {
			task = other.Name
		}
	}
	parts := []string{project, task, space.Name}
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), " / ")
}
