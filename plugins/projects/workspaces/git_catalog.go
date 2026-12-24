package projects

import (
	"context"
	"net/http"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
	codehosting "github.com/cocofhu/grasp/plugins/code-hosting/hosts"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/internal/store"
)

type catalogUpdate struct {
	allowClone bool
	reconcile  bool
}

// Serialize only catalog replacement. Git and setup run independently in
// each workspace while its checkout reservation keeps its binding visible.
func (s *Service) publishGitCatalog(ctx context.Context, project store.Project, guest worktree.Credentials, binding store.CheckoutBinding) (catalogUpdate, error) {
	candidate := binding.RepositoryID
	var update catalogUpdate
	err := s.store.WithGitCatalog(ctx, project, func(work context.Context, current store.Project, spaces []store.TaskSpace) error {
		members := installed(spaces)
		update.allowClone = candidate != "" && !members[candidate]
		if candidate != "" && !update.allowClone {
			return nil
		}
		now, err := s.store.Now(work)
		if err != nil {
			return err
		}
		for _, space := range spaces {
			if space.CheckoutUntil > now.Unix() && space.CheckoutRepoID != "" {
				members[space.CheckoutRepoID] = true
			}
		}
		if candidate != "" {
			members[candidate] = true
		}
		credentials, err := s.gitCredentials(current, members, candidate)
		if err != nil {
			return err
		}
		if candidate != "" {
			if len(credentials) == 0 {
				return nil
			}
			// An invalid or cancelled checkout must never enter a peer's
			// catalog. Publish only after validation, under the same lease.
			if err := binding.Publish(work); err != nil {
				return err
			}
			update.reconcile = true
		}
		return guest.RefreshProjectGit(work, credentials)
	})
	return update, err
}

func installed(spaces []store.TaskSpace) map[string]bool {
	ready := make(map[string]bool)
	for _, space := range spaces {
		for _, member := range space.Repos {
			if member.Ready {
				ready[member.RepositoryID] = true
			}
		}
	}
	return ready
}

// An existing checkout keeps its original URL. A catalog move can happen
// even after backup, so restoring files must not require the new location.
// Only the same URL can supply credentials. New clones still require a match.
func (s *Service) gitCredentials(project store.Project, members map[string]bool, candidate string) ([]hostingapi.GitCredential, error) {
	var credentials []hostingapi.GitCredential
	for _, base := range project.Repos {
		if !members[base.RepositoryID] {
			continue
		}
		repository, err := s.repositories.Get(base.RepositoryID)
		if err != nil {
			return nil, err
		}
		if repository.RepoURL != base.RepoURL {
			if base.RepositoryID == candidate {
				return nil, conflict("repository location changed")
			}
			continue
		}
		if repository.CredentialID == "" {
			continue
		}
		item, err := codehosting.ResolveRepositoryCredential(base.RepoDirName, base.RepoURL, repository.CredentialID, s.resolve)
		if err != nil {
			return nil, apperr.Wrap(err, http.StatusBadRequest, agentcodes.CredentialInvalid, "repository credential unavailable", nil)
		}
		credentials = append(credentials, item)
	}
	return credentials, nil
}
