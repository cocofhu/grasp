package app

import (
	"fmt"
	"net/http"
	"strings"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	projectscodes "github.com/cocofhu/grasp/plugins/projects/api/errcodes"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
)

// Freeze the caller's branch selection. An empty branch lets Git resolve
// the remote HEAD at checkout, even if the catalog suggests another branch.
func fromRepository(p *api.Repository, branch string, position int) reporef.SessionRepo {
	return reporef.SessionRepo{
		Position:     position,
		RepositoryID: p.ID,
		Name:         p.Name,
		RepoURL:      strings.TrimSpace(p.RepoURL),
		RepoDirName:  resolvedRepoDir(p.RepoDirName, p.RepoURL),
		Branch:       strings.TrimSpace(branch),
	}
}

func resolvedRepoDir(dir, repoURL string) string {
	name := strings.TrimSpace(dir)
	if name == "" {
		name = reporef.RepoNameFromURL(repoURL)
	}
	if name == "" {
		name = "repo"
	}
	return name
}

// ValidateSessionRepos rejects clone directories used twice and unusable branches.
func ValidateSessionRepos(repos []reporef.SessionRepo) error {
	if err := validateRepoDirs(repos); err != nil {
		return err
	}
	return validateRepoBranches(repos)
}

func validateRepoDirs(repos []reporef.SessionRepo) error {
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
		return apperr.New(http.StatusBadRequest, projectscodes.RepoDirConflict,
			fmt.Sprintf("directory name %s is used by repositories %s", dir, strings.Join(names[dir], ", ")),
			map[string]any{"dir": dir, "repos": names[dir]})
	}
	return nil
}

func validateRepoBranches(repos []reporef.SessionRepo) error {
	for _, repo := range repos {
		if strings.ContainsAny(repo.Branch, " |,") {
			return apperr.New(http.StatusBadRequest, projectscodes.BranchInvalidRepo,
				fmt.Sprintf("branch name of repository %s must not contain spaces, | or ,", repo.Name),
				map[string]any{"repo": repo.Name})
		}
	}
	return nil
}
