package projects

import (
	"context"
	"errors"
	"net/http"
	"path"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	projectscodes "github.com/cocofhu/grasp/plugins/projects/api/errcodes"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/internal/store"
)

func treeOf(project store.Project, space store.TaskSpace, member api.Repo) (worktree.Tree, error) {
	base, ok := baseOf(project, member.RepositoryID)
	if !ok || base.RepoDirName != member.RepoDirName {
		return worktree.Tree{}, conflict("unknown repository")
	}
	tree := worktree.Tree{RepoDir: base.RepoDirName, URL: base.RepoURL, Branch: member.Branch, BaseSHA: member.BaseSHA}
	if space.ID != project.DefaultSpaceID {
		tree.SpaceID = space.ID
	}
	return tree, nil
}

// Validate checks every successful checkout before release and on recovery,
// including successful members of partial groups.
func (s *Service) Validate(ctx context.Context, user, projectID string, sb worktree.Validator) error {
	if sb == nil {
		return unavailable()
	}
	// An archive has already fenced new users before this internal backup preflight.
	project, err := s.store.Owned(ctx, user, projectID)
	if err != nil {
		return err
	}
	spaces, err := s.store.Spaces(ctx, []string{project.ID})
	if err != nil {
		return err
	}
	var checks []worktree.Tree
	for _, sp := range spaces {
		// An interrupted removal can have already removed some members.
		if sp.RemovalID != "" {
			continue
		}
		dir, err := workspaceDir(project, sp)
		if err != nil {
			return err
		}
		isolated := sp.Kind == workspaceapi.WorkspaceIsolated
		if len(sp.Repos) == 0 && sp.Ready && dir != "." {
			checks = append(checks, worktree.Tree{SpaceID: sp.ID, Isolated: isolated})
		}
		for _, member := range sp.Repos {
			if !member.Ready {
				continue
			}
			tree, err := treeOf(project, sp, member)
			if err != nil {
				return err
			}
			tree.Isolated = isolated
			checks = append(checks, tree)
		}
	}
	retained, err := s.store.RetainedTrees(ctx, project.ID)
	if err != nil {
		return err
	}
	checks = append(checks, retained...)
	if err := sb.ValidateWorktrees(ctx, checks); err != nil {
		return checkoutError(checks, err)
	}
	// A cold restore owns the guest exclusively. A previous controller
	// may have left an unconfirmed checkout behind. Only install the
	// confirmed bindings that also passed preflight.
	credentials, err := s.gitCredentials(project, installed(spaces), "")
	if err != nil || len(credentials) == 0 {
		return err
	}
	if guest, ok := sb.(worktree.Credentials); ok {
		return guest.RefreshProjectGit(ctx, credentials)
	}
	return nil
}

func checkoutError(trees []worktree.Tree, err error) error {
	var invalid *worktree.InvalidCheckout
	if !errors.As(err, &invalid) || invalid.Index < 0 || invalid.Index >= len(trees) {
		return err
	}
	tree := trees[invalid.Index]
	if tree.SpaceID == "" || tree.RepoDir == "" || tree.Branch == "" {
		return err
	}
	return apperr.Wrap(err, http.StatusConflict, projectscodes.SandboxCheckoutMismatch,
		"check the workspace directory and Git worktree links before stopping the sandbox",
		map[string]any{"path": path.Join(memberDir, tree.SpaceID, tree.RepoDir)})
}
