package store

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/repository"
)

// CheckProjectRemoval runs while the caller holds the catalog lock. Folder.Repos
// is the union of the initial and all descendant selections, including partial
// checkouts. Workspace names are private even though projects are shared.
func (s *Store) CheckProjectRemoval(ctx context.Context, projectID, user string) error {
	var matches []string
	var folders []Folder
	used := false
	err := s.dbFor(ctx).Select("id", "owner", "repos").FindInBatches(&folders, 128, func(_ *gorm.DB, _ int) error {
		for _, f := range folders {
			if !slices.ContainsFunc(f.Repos, func(r repository.SessionRepo) bool { return r.ProjectID == projectID }) {
				continue
			}
			used = true
			if f.Owner == user {
				matches = append(matches, f.ID)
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
				if repo.ProjectID == projectID {
					names = append(names, locationName(byID, space))
					break
				}
			}
		}
	}
	return apperr.New(http.StatusConflict, apperr.ProjectInUse, "repository is used by a workspace",
		map[string]any{"locations": strings.Join(names, ", ")})
}

func locationName(spaces map[string]TaskSpace, space TaskSpace) string {
	parts := []string{space.Name}
	for space.ParentID != "" && len(parts) < len(spaces) {
		parent, ok := spaces[space.ParentID]
		if !ok || parent.FolderID != space.FolderID {
			break
		}
		space = parent
		parts = append(parts, space.Name)
	}
	slices.Reverse(parts)
	return strings.Join(parts, " / ")
}
