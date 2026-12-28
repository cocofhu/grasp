package projects

import (
	"context"
	"strings"

	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/internal/store"
)

// AddRepository publishes the selection once. A lost response can be
// reconciled by listing the root. Only Retry can alter a failed checkout.
func (s *Service) AddRepository(ctx context.Context, user, id, _ string, in api.AddRepositoryInput) (api.Project, error) {
	p, unlock, err := s.mutate(ctx, user, id)
	if err != nil {
		return api.Project{}, err
	}
	defer unlock()
	root, err := s.space(ctx, p, p.DefaultSpaceID)
	if err != nil {
		return api.Project{}, err
	}
	if p.Revision != in.Revision || root.Revision != in.SpaceRevision || findRepo(root, in.RepositoryID) != nil {
		return api.Project{}, conflict("project selection changed")
	}
	if !root.Ready {
		return api.Project{}, conflict("finish pending checkout first")
	}
	selected, err := s.snapshot([]reporef.RepoChoice{{RepositoryID: in.RepositoryID, Branch: strings.TrimSpace(in.Branch)}})
	if err != nil {
		return api.Project{}, err
	}
	r := selected[0]
	if base, known := baseOf(p, r.RepositoryID); known {
		if base.RepoURL != r.RepoURL || base.RepoDirName != r.RepoDirName {
			return api.Project{}, conflict("repository location changed")
		}
	} else {
		r.Position = len(p.Repos)
		p.Repos = append(p.Repos, r)
	}
	if err := checkBases(p.Repos); err != nil {
		return api.Project{}, err
	}
	member := api.Repo{RepositoryID: r.RepositoryID, Name: r.Name, RepoDirName: r.RepoDirName, Branch: r.Branch}
	root.Ready = false
	root.Repos = append(root.Repos, member)
	err = s.publish(ctx, []api.Repo{member}, func(tx context.Context) error { return s.store.AppendRepository(tx, &p, &root) })
	if err != nil {
		return api.Project{}, err
	}
	if _, err = s.prepare(ctx, p, store.TaskSpace{}, &root, map[string]bool{r.RepositoryID: true}); err != nil {
		return api.Project{}, err
	}
	current, err := s.project(ctx, user, id)
	if err != nil {
		return api.Project{}, err
	}
	views, err := s.views(ctx, []store.Project{current})
	if err != nil {
		return api.Project{}, err
	}
	return views[0], nil
}
