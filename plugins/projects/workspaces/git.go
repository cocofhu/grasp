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
		"check the workspace directory and branch before stopping the sandbox",
		map[string]any{"path": path.Join(memberDir, tree.SpaceID, tree.RepoDir), "branch": tree.Branch})
}

func (s *Service) pair(ctx context.Context, project store.Project, spaceID string, in api.ReviewInput) (worktree.Pair, error) {
	var pair worktree.Pair
	if spaceID == "" || spaceID == project.DefaultSpaceID || in.TargetID == "" || spaceID == in.TargetID || in.RepositoryID == "" {
		return pair, invalid("select a different target for the repository")
	}
	for _, item := range []struct {
		id   string
		dest *worktree.Tree
	}{{spaceID, &pair.Source}, {in.TargetID, &pair.Target}} {
		sp, err := s.space(ctx, project, item.id)
		if err != nil {
			return pair, err
		}
		r := findRepo(sp, in.RepositoryID)
		if !sp.Ready || r == nil || !r.Ready {
			return pair, conflict("repository is not ready on both sides")
		}
		*item.dest, err = treeOf(project, sp, *r)
		if err != nil {
			return pair, err
		}
	}
	return pair, nil
}

func (s *Service) Review(ctx context.Context, user, projectID, spaceID string, in api.ReviewInput) (api.Review, error) {
	project, err := s.project(ctx, user, projectID)
	if err != nil {
		return api.Review{}, err
	}
	pair, err := s.pair(ctx, project, spaceID, in)
	if err != nil {
		return api.Review{}, err
	}
	sb, release, err := s.open(ctx, project)
	if err != nil {
		return api.Review{}, err
	}
	defer release()
	pair.SummaryOnly = in.SummaryOnly
	view, err := sb.ReviewWorktree(ctx, pair)
	if err != nil {
		return api.Review{}, conflict("workspace comparison failed")
	}
	return api.Review{ReviewInput: in, HeadSHA: view.HeadSHA, TargetSHA: view.TargetSHA,
		Branch: view.Branch, TargetBranch: view.TargetBranch, Dirty: view.Dirty, TargetDirty: view.TargetDirty,
		TargetSparse: view.TargetSparse, PathBlocked: view.PathBlocked,
		Diff: view.Diff, Truncated: view.Truncated, Conflict: view.Conflict, Mergeable: view.Mergeable}, nil
}

func (s *Service) Merge(ctx context.Context, user, projectID, spaceID string, in api.MergeInput) (api.MergeResult, error) {
	if in.SummaryOnly || in.HeadSHA == "" || in.TargetSHA == "" || in.Branch == "" || in.TargetBranch == "" {
		return api.MergeResult{}, invalid("merge requires the exact reviewed branches and commits")
	}
	project, unlock, err := s.mutate(ctx, user, projectID)
	if err != nil {
		return api.MergeResult{}, err
	}
	defer unlock()
	pair, err := s.pair(ctx, project, spaceID, in.ReviewInput)
	if err != nil {
		return api.MergeResult{}, err
	}
	sb, release, err := s.open(ctx, project)
	if err != nil {
		return api.MergeResult{}, err
	}
	defer release()
	out, err := sb.MergeWorktree(ctx, pair, worktree.Review{HeadSHA: in.HeadSHA, TargetSHA: in.TargetSHA, Branch: in.Branch, TargetBranch: in.TargetBranch})
	if err != nil {
		return api.MergeResult{}, conflict("cannot merge. Check both working trees and review again")
	}
	return api.MergeResult{Merged: !out.Conflict, Conflict: out.Conflict, SHA: out.SHA}, nil
}
