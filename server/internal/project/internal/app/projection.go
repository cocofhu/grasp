package app

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/project/api"
	"github.com/cocofhu/grasp/internal/repository"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// FromProject freezes a repository at a position, on branch or its
// default branch.
func FromProject(p *api.Project, branch string, position int) repository.SessionRepo {
	b := strings.TrimSpace(branch)
	if b == "" {
		b = strings.TrimSpace(p.DefaultBranch)
	}
	return repository.SessionRepo{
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
func ValidateSessionRepos(repos []repository.SessionRepo) error {
	if err := validateRepoDirs(repos); err != nil {
		return err
	}
	return validateRepoBranches(repos)
}

func validateRepoDirs(repos []repository.SessionRepo) error {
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
		return apperr.New(http.StatusBadRequest, apperr.RepoDirConflict,
			fmt.Sprintf("directory name %s is used by repositories %s", dir, strings.Join(names[dir], ", ")),
			map[string]any{"dir": dir, "repos": names[dir]})
	}
	return nil
}

func validateRepoBranches(repos []repository.SessionRepo) error {
	for _, repo := range repos {
		if strings.ContainsAny(repo.Branch, " |,") {
			return apperr.New(http.StatusBadRequest, apperr.BranchInvalidRepo,
				fmt.Sprintf("branch name of repository %s must not contain spaces, | or ,", repo.Name),
				map[string]any{"repo": repo.Name})
		}
	}
	return nil
}
