package engine

import (
	"net/http"
	"strings"

	workflowapi "github.com/cocofhu/grasp/internal/workflow/api"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/project"
)

// snapshotRunRepos freezes the repositories a run clones. A nil picked list
// takes every repository bound to the workflow on its default branch; an
// explicit list (including an empty one) may only pick bound repositories.
func (e *Engine) snapshotRunRepos(def workflowapi.Definition, picked *[]models.RepoChoice) ([]models.SessionRepo, error) {
	var bound []models.RepoChoice
	if def.Defaults != nil {
		bound = def.Defaults.Repos
	}
	choices := bound
	if picked != nil {
		allowed := make(map[string]bool, len(bound))
		for _, b := range bound {
			allowed[strings.TrimSpace(b.ProjectID)] = true
		}
		choices = make([]models.RepoChoice, 0, len(*picked))
		seen := map[string]bool{}
		for _, c := range *picked {
			id := strings.TrimSpace(c.ProjectID)
			if !allowed[id] {
				return nil, apperr.New(http.StatusBadRequest, apperr.RunRepoUnbound, "repository "+id+" is not bound to this workflow", map[string]any{"repo": id})
			}
			if seen[id] {
				continue
			}
			seen[id] = true
			choices = append(choices, models.RepoChoice{ProjectID: id, Branch: c.Branch})
		}
	}
	if len(choices) == 0 {
		return nil, nil
	}
	out := make([]models.SessionRepo, 0, len(choices))
	for i, c := range choices {
		p, found, err := e.projects.Lookup(strings.TrimSpace(c.ProjectID))
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, apperr.New(http.StatusBadRequest, apperr.RunRepoDeleted, "repository "+c.ProjectID+" bound to the workflow was deleted", map[string]any{"repo": c.ProjectID})
		}
		out = append(out, project.FromProject(&p, c.Branch, i))
	}
	if err := project.ValidateSessionRepos(out); err != nil {
		return nil, err
	}
	return out, nil
}
