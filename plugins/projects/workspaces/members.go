package projects

import (
	"context"
	"strings"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/membership"
)

// SetMemberHooks supplies account checks and an audit append on the same transaction.
func (s *Service) SetMemberHooks(active func(context.Context, string) error, audit func(context.Context, string, string, string, string) error) {
	s.activeAccount, s.auditMember = active, audit
}

func (s *Service) activeRoster(ctx context.Context, r membership.Roster) error {
	if s.activeAccount == nil || s.activeAccount(ctx, r.Actor) != nil || r.Role != membership.Owner && s.activeAccount(ctx, r.Members[0].Username) != nil {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (s *Service) Members(ctx context.Context, actor, id string) (membership.Roster, error) {
	r, err := s.store.ReadRoster(ctx, actor, id)
	if err == nil {
		err = s.activeRoster(ctx, r)
	}
	if err != nil {
		return membership.Roster{}, lookupError(err)
	}
	if r.Role != membership.Owner && r.Role != membership.Admin {
		for _, m := range r.Members {
			if m.Username == actor {
				r.Members = []membership.Member{m}
				break
			}
		}
	}
	return r, nil
}

func (s *Service) ChangeMember(ctx context.Context, actor, id, _ string, in membership.Change) (map[string]bool, error) {
	err := s.store.EditRoster(ctx, actor, id, func(tx context.Context, r membership.Roster) (*membership.Change, error) {
		return s.grantChange(tx, actor, id, r, in)
	})
	if err != nil {
		return nil, lookupError(err)
	}
	return map[string]bool{"ok": true}, nil
}

// SharedProjects provides metadata only. It never feeds the execution picker.
func (s *Service) SharedProjects(ctx context.Context, actor string) ([]api.Project, error) {
	rows, err := s.store.Shared(ctx, actor)
	if err != nil {
		return nil, err
	}
	list := make([]api.Project, 0, len(rows))
	if len(rows) == 0 || actor == "" || s.activeAccount == nil || s.activeAccount(ctx, actor) != nil {
		return list, nil
	}
	owners := make(map[string]bool)
	ids := make([]string, 0, len(rows))
	index := make(map[string]int)
	for _, p := range rows {
		if _, ok := owners[p.Owner]; !ok {
			owners[p.Owner] = s.activeAccount(ctx, p.Owner) == nil
		}
		if !owners[p.Owner] {
			continue
		}
		index[p.ID] = len(list)
		ids = append(ids, p.ID)
		list = append(list, api.Project{ID: p.ID, Name: p.Name, Icon: p.Icon, Revision: p.Revision, DefaultSpaceID: p.DefaultSpaceID, Spaces: []api.Space{}})
	}
	if len(ids) == 0 {
		return list, nil
	}
	spaces, err := s.store.Spaces(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, sp := range spaces {
		item := &list[index[sp.ProjectID]]
		v := spaceView(sp)
		for i, m := range v.Repos {
			v.Repos[i] = api.Repo{RepositoryID: m.RepositoryID, Name: m.Name, RepoDirName: m.RepoDirName, Branch: m.Branch, Ready: m.Ready}
		}
		item.Spaces = append(item.Spaces, v)
	}
	return list, nil
}

func (s *Service) grantChange(tx context.Context, actor, id string, r membership.Roster, in membership.Change) (*membership.Change, error) {
	if err := s.activeRoster(tx, r); err != nil {
		return nil, err
	}
	if in.Revision != r.Revision {
		return nil, conflict("membership changed")
	}
	target := strings.TrimSpace(in.Username)
	if target == "" || target != in.Username || len(target) > 191 || in.Remove != (in.Role == membership.NoGrant) {
		return nil, invalid("invalid project member")
	}
	var old membership.Role
	for _, m := range r.Members {
		if m.Username == target {
			old = m.Role
		}
	}
	if old == membership.Owner || in.Role == membership.Owner || actor == target && !in.Remove {
		return nil, gorm.ErrRecordNotFound
	}
	if actor != target && r.Role != membership.Owner && (r.Role != membership.Admin || old == membership.Admin || in.Role == membership.Admin) {
		return nil, gorm.ErrRecordNotFound
	}
	if !in.Remove {
		if in.Role != membership.Admin && in.Role != membership.Developer && in.Role != membership.Viewer {
			return nil, invalid("invalid project role")
		}
		if s.activeAccount(tx, target) != nil {
			return nil, invalid("account unavailable")
		}
	}
	if old == in.Role {
		return nil, conflict("membership already current")
	}
	if s.auditMember == nil {
		return nil, conflict("audit unavailable")
	}
	if err := s.auditMember(tx, actor, id, target, string(in.Role)); err != nil {
		return nil, err
	}
	return &in, nil

}
