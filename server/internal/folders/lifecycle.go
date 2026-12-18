package folders

import (
	"context"
	"slices"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/folders/api"
	"github.com/cocofhu/grasp/internal/folders/internal/store"
	"github.com/cocofhu/grasp/internal/sandboxgw"
)

// SetWorkspaceSessions wires the conversation owner before serving requests.
func (s *Service) SetWorkspaceSessions(sessions api.WorkspaceSessions) {
	s.sessions = sessions
}

// LockSession revalidates an earlier resolution inside the transaction that
// publishes a new or resumed session. BeginRemoval writes the same row, so it
// either blocks this admission or waits until the session is visible.
func (s *Service) LockSession(ctx context.Context, user string, loc api.Location) error {
	t, err := s.store.LockSessionSpace(ctx, loc.FolderID, loc.SpaceID)
	if err != nil {
		return lookupError(err)
	}
	f, err := s.folder(ctx, user, loc.FolderID)
	if err != nil {
		return err
	}
	if !t.Ready || t.RemovalID != "" {
		return conflict("workspace unavailable for session creation")
	}
	repos, err := spaceRepos(f, t)
	if err != nil {
		return err
	}
	if !slices.Equal(repos, loc.SpaceRepos) {
		return conflict("workspace changed before session creation")
	}
	return nil
}

func (s *Service) SetVisibility(ctx context.Context, user, folderID, spaceID string, in api.VisibilityInput) (api.Space, error) {
	if in.Hidden == nil || folderID == "" || spaceID == "" {
		return api.Space{}, invalid("workspace and visibility are required")
	}
	f, err := s.folder(ctx, user, folderID)
	if err != nil {
		return api.Space{}, err
	}
	if spaceID == f.DefaultSpaceID {
		return api.Space{}, invalid("the folder root is always visible")
	}
	t, err := s.space(ctx, f, spaceID)
	if err != nil {
		return api.Space{}, err
	}
	if err := s.store.SetHidden(ctx, t, *in.Hidden); err != nil {
		return api.Space{}, err
	}
	t, err = s.space(ctx, f, spaceID)
	return spaceView(t), err
}

type removalPlan struct {
	spaces []store.TaskSpace
	ids    []string
	trees  []sandboxgw.WorkspaceRemoval
	key    string
	retry  bool
}

// removalSelection walks the logical tree only. Never infer descendants from
// physical paths, which are siblings regardless of workspace nesting.
func removalSelection(f store.Folder, rows []store.TaskSpace, id string, descendants bool) (removalPlan, error) {
	var plan removalPlan
	if id == "" || id == f.DefaultSpaceID {
		return plan, invalid("cannot delete the folder root")
	}
	children := make(map[string][]store.TaskSpace)
	for _, t := range rows {
		if t.ID == id {
			plan.spaces = append(plan.spaces, t)
			plan.retry = t.RemovalID != ""
		}
		children[t.ParentID] = append(children[t.ParentID], t)
	}
	if len(plan.spaces) == 0 {
		return plan, lookupError(gorm.ErrRecordNotFound)
	}
	for i := 0; i < len(plan.spaces); i++ {
		t := plan.spaces[i]
		if t.ID == f.DefaultSpaceID || i >= len(rows) {
			return plan, conflict("invalid workspace hierarchy")
		}
		plan.ids = append(plan.ids, t.ID)
		if descendants {
			plan.spaces = append(plan.spaces, children[t.ID]...)
		}
	}
	return plan, nil
}

// RemovalPreview reads the entire subtree, including hidden workspaces and
// active sessions, without waking a sandbox or starting a removal.
func (s *Service) RemovalPreview(ctx context.Context, user, folderID, spaceID string) (api.RemovalPreview, error) {
	f, err := s.folder(ctx, user, folderID)
	if err != nil {
		return api.RemovalPreview{}, err
	}
	rows, err := s.store.Spaces(ctx, []string{f.ID})
	if err != nil {
		return api.RemovalPreview{}, err
	}
	plan, err := removalSelection(f, rows, spaceID, true)
	if err != nil {
		return api.RemovalPreview{}, err
	}
	if s.sessions == nil {
		return api.RemovalPreview{}, unavailable()
	}
	sessions, err := s.sessions.PreviewWorkspaceSessions(ctx, user, f.ID, plan.ids)
	return api.RemovalPreview{Sessions: sessions}, err
}

func sameIDs(expected, actual []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(expected)), slices.Sorted(slices.Values(actual)))
}

func planRemoval(f store.Folder, rows []store.TaskSpace, id string, in api.DeleteInput) (removalPlan, error) {
	plan, err := removalSelection(f, rows, id, in.DeleteChildren)
	if err != nil {
		return plan, err
	}
	for _, t := range plan.spaces {
		space := sandboxgw.WorkspaceRemoval{SpaceID: t.ID, Trees: []sandboxgw.Worktree{}}
		for _, member := range t.Repos {
			if setupActive(member) {
				return plan, conflict("workspace setup is still active")
			}
			if !member.Ready {
				continue
			}
			tree, err := treeOf(f, t, member)
			if err != nil {
				return plan, err
			}
			space.Trees = append(space.Trees, tree)
		}
		space.AllowMissing = plan.retry || !t.Ready && len(space.Trees) == 0
		plan.trees = append(plan.trees, space)
	}
	if in.ExpectedSpaceIDs != nil && !sameIDs(in.ExpectedSpaceIDs, plan.ids) {
		return plan, conflict("workspace selection changed since confirmation")
	}
	// Confirmation snapshots may be refreshed independently of the options.
	in.ExpectedSpaceIDs, in.ExpectedSessionIDs = nil, nil
	plan.key = digest(struct {
		IDs     []string
		Options api.DeleteInput
	}{plan.ids, in})
	for _, t := range plan.spaces {
		if plan.retry && t.RemovalID != plan.key || !plan.retry && t.RemovalID != "" {
			return plan, conflict("retry removal with the original selection")
		}
	}
	return plan, nil
}

func (s *Service) checkRemovalSessions(ctx context.Context, user, folderID string, plan removalPlan, in api.DeleteInput) error {
	if err := s.sessions.CheckWorkspaceSessions(ctx, user, folderID, plan.ids); err != nil {
		return err
	}
	if !in.DeleteSessions || in.ExpectedSessionIDs == nil {
		return nil
	}
	sessions, err := s.sessions.PreviewWorkspaceSessions(ctx, user, folderID, plan.ids)
	if err != nil {
		return err
	}
	// Session retirement is atomic. A retry after it committed can still
	// carry the original confirmation, with no conversations left to delete.
	if plan.retry && len(sessions) == 0 {
		return nil
	}
	ids := make([]string, len(sessions))
	for i, session := range sessions {
		ids[i] = session.ID
	}
	if !sameIDs(in.ExpectedSessionIDs, ids) {
		return conflict("conversation selection changed since confirmation")
	}
	return nil
}

// DeleteSpace preflights all members before making a durable reservation.
// An interrupted cleanup can resume only with the same selected IDs and
// options. No retry may recreate or overwrite a removed checkout.
func (s *Service) DeleteSpace(ctx context.Context, user, folderID, spaceID string, in api.DeleteInput) (api.Folder, error) {
	f, unlock, err := s.mutate(ctx, user, folderID)
	if err != nil {
		return api.Folder{}, err
	}
	defer unlock()
	rows, err := s.store.Spaces(ctx, []string{f.ID})
	if err != nil {
		return api.Folder{}, err
	}
	plan, err := planRemoval(f, rows, spaceID, in)
	if err != nil {
		return api.Folder{}, err
	}
	if s.sessions == nil {
		return api.Folder{}, unavailable()
	}
	if err := s.checkRemovalSessions(ctx, user, f.ID, plan, in); err != nil {
		return api.Folder{}, err
	}
	sb, release, err := s.open(ctx, f)
	if err != nil {
		return api.Folder{}, err
	}
	defer release()
	if !plan.retry {
		if err := sb.RemoveWorktrees(ctx, plan.trees, true); err != nil {
			return api.Folder{}, conflict("workspace has local changes or cannot be verified")
		}
		if err := s.store.BeginRemoval(ctx, &f, plan.spaces, plan.key); err != nil {
			return api.Folder{}, err
		}
		// A second controller could have admitted a session during a slow
		// sandbox wake. Recheck after blocking new admissions in the database.
		if err := s.checkRemovalSessions(ctx, user, f.ID, plan, in); err != nil {
			return api.Folder{}, err
		}
	}
	if err := sb.RemoveWorktrees(ctx, plan.trees, false); err != nil {
		return api.Folder{}, conflict("worktree removal incomplete")
	}
	if err := s.sessions.RetireWorkspaceSessions(ctx, user, f.ID, plan.ids, in.DeleteSessions); err != nil {
		return api.Folder{}, err
	}
	if err := s.store.FinishRemoval(ctx, &f, plan.ids, plan.key); err != nil {
		return api.Folder{}, err
	}
	list, err := s.views(ctx, []store.Folder{f})
	if err != nil {
		return api.Folder{}, err
	}
	return list[0], nil
}
