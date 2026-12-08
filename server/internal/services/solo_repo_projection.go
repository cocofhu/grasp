package services

import (
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// SoloRepoChoice is one repository selected when a Solo session starts.
type SoloRepoChoice = models.RepoChoice

// SessionRepoFromProject freezes a repository at a position, on branch or its
// default branch.
func SessionRepoFromProject(p *models.Project, branch string, position int) models.SessionRepo {
	b := strings.TrimSpace(branch)
	if b == "" {
		b = strings.TrimSpace(p.DefaultBranch)
	}
	return models.SessionRepo{
		Position:    position,
		ProjectID:   p.ID,
		Name:        p.Name,
		RepoURL:     strings.TrimSpace(p.RepoURL),
		RepoDirName: resolvedRepoDir(p.RepoDirName, p.RepoURL),
		Branch:      b,
	}
}

func resolvedRepoDir(dir, repoURL string) string {
	name := strings.TrimSpace(dir)
	if name == "" {
		name = sandbox.RepoNameFromURL(repoURL)
	}
	if name == "" {
		name = "repo"
	}
	return name
}

// ValidateSessionRepos rejects clone directories used twice and unusable branches.
func ValidateSessionRepos(repos []models.SessionRepo) error {
	if err := validateRepoDirs(repos); err != nil {
		return err
	}
	return validateRepoBranches(repos)
}

func validateRepoDirs(repos []models.SessionRepo) error {
	order := make([]string, 0)
	names := map[string][]string{}
	for _, repo := range repos {
		dir := repo.RepoDirName
		if _, ok := names[dir]; !ok {
			order = append(order, dir)
		}
		names[dir] = append(names[dir], repo.Name)
	}
	for _, dir := range order {
		if len(names[dir]) < 2 {
			continue
		}
		return soloErrParams(http.StatusBadRequest, apperr.RepoDirConflict,
			"directory name %s is used by repositories %s",
			map[string]any{"dir": dir, "repos": names[dir]},
			dir, strings.Join(names[dir], ", "))
	}
	return nil
}

func validateRepoBranches(repos []models.SessionRepo) error {
	for _, repo := range repos {
		if strings.ContainsAny(repo.Branch, " |,") {
			return soloErrParams(http.StatusBadRequest, apperr.BranchInvalidRepo,
				"branch name of repository %s must not contain spaces, | or ,",
				map[string]any{"repo": repo.Name}, repo.Name)
		}
	}
	return nil
}
