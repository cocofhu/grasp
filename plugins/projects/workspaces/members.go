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
	if in.CheckOnly {
		return s.checkCandidate(ctx, actor, id, in)
	}
	// Old workers cannot authorize a shared turn. Keep revocation and
	// read-only candidate checks available while holding back new grants.
	if s.legacyProjectWriters && !in.Remove {
		return nil, unavailable()
	}
	err := s.store.EditRoster(ctx, actor, id, func(tx context.Context, r membership.Roster) (*membership.Change, error) {
		return s.grantChange(tx, actor, id, r, in)
	})
	if err != nil {
		s.auditRejection(ctx, actor, id, "project.member.change", "")
		return nil, lookupError(err)
	}
	return map[string]bool{"ok": true}, nil
}

// checkCandidate accepts only an exact account name. It never lists the
// installation's accounts, distinguishes reasons for unavailability or
// authorizes a later write. ChangeMember repeats every check when saving.
func (s *Service) checkCandidate(ctx context.Context, actor, id string, in membership.Change) (map[string]bool, error) {
	r, err := s.Members(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if r.Role != membership.Owner && r.Role != membership.Admin {
		return nil, lookupError(gorm.ErrRecordNotFound)
	}
	if in.Revision != r.Revision {
		return nil, conflict("membership changed")
	}
	if in.Role != membership.NoGrant || in.Execution || in.Remove || !validMemberName(in.Username) {
		return nil, invalid("invalid project member lookup")
	}
	for _, m := range r.Members {
		if m.Username == in.Username {
			return map[string]bool{"ok": false}, nil
		}
	}
	return map[string]bool{"ok": s.activeAccount(ctx, in.Username) == nil}, nil
}

func validMemberName(name string) bool {
	return name != "" && name == strings.TrimSpace(name) && len(name) <= 191
}

// SharedProjects lists both metadata-only and executable projects without scripts.
func (s *Service) SharedProjects(ctx context.Context, actor string) ([]api.Project, error) {
	return s.sharedViews(ctx, actor, false)
}

func (s *Service) sharedViews(ctx context.Context, actor string, executing bool) ([]api.Project, error) {
	rows, err := s.sharedRows(ctx, actor, executing)
	if err != nil {
		return nil, err
	}
	list := make([]api.Project, 0, len(rows))
	if len(rows) == 0 {
		return list, nil
	}

	ids := make([]string, 0, len(rows))
	index := make(map[string]int)
	for _, p := range rows {
		index[p.ID] = len(list)
		ids = append(ids, p.ID)
		list = append(list, api.Project{Shared: true, Execution: p.Execution, Collaborative: p.Execution, ID: p.ID, Name: p.Name, Icon: p.Icon, Revision: p.Revision, DefaultSpaceID: p.DefaultSpaceID, Spaces: []api.Space{}})
	}
	spaces, err := s.store.Spaces(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, sp := range spaces {
		item := &list[index[sp.ProjectID]]
		v := sharedSpace(spaceView(sp))
		item.Spaces = append(item.Spaces, v)
	}
	return list, nil
}

func sharedSpace(v api.Space) api.Space {
	for i, m := range v.Repos {
		v.Repos[i] = api.Repo{RepositoryID: m.RepositoryID, Name: m.Name, RepoDirName: m.RepoDirName, Branch: m.Branch, Ready: m.Ready}
	}
	return v
}

func (s *Service) grantChange(tx context.Context, actor, id string, r membership.Roster, in membership.Change) (*membership.Change, error) {
	if err := s.activeRoster(tx, r); err != nil {
		return nil, err
	}
	if in.Revision != r.Revision {
		return nil, conflict("membership changed")
	}
	target := in.Username
	if !validMemberName(target) || in.Remove != (in.Role == membership.NoGrant) {
		return nil, invalid("invalid project member")
	}
	if in.Execution && (r.Role != membership.Owner || in.Remove || (in.Role != membership.Admin && in.Role != membership.Developer)) {
		return nil, invalid("only the owner can grant project execution to an admin or developer")
	}
	var old membership.Role
	var executing bool
	for _, m := range r.Members {
		if m.Username == target {
			old, executing = m.Role, m.Execution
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
	if old == in.Role && executing == in.Execution {
		return nil, conflict("membership already current")
	}
	if s.auditMember == nil {
		return nil, conflict("audit unavailable")
	}
	if err := s.auditMember(tx, actor, id, target, string(in.Grant())); err != nil {
		return nil, err
	}
	return &in, nil
}
