package projects

import (
	"context"

	"github.com/cocofhu/grasp/internal/projects/api"
	"github.com/cocofhu/grasp/internal/projects/internal/store"
	"github.com/cocofhu/grasp/internal/sandboxgw"
)

func treeOf(project store.Project, space store.TaskSpace, member api.Repo) (sandboxgw.Worktree, error) {
	base, ok := baseOf(project, member.RepositoryID)
	if !ok || base.RepoDirName != member.RepoDirName {
		return sandboxgw.Worktree{}, conflict("unknown repository")
	}
	tree := sandboxgw.Worktree{RepoDir: base.RepoDirName, URL: base.RepoURL, Branch: member.Branch, BaseSHA: member.BaseSHA}
	if space.ID != project.DefaultSpaceID {
		tree.SpaceID = space.ID
	}
	return tree, nil
}

// Validate checks every successful checkout, including successful members of
// partial groups. It never clones or checks out over recovered changes.
func (s *Service) Validate(ctx context.Context, user, projectID string, sb *sandboxgw.Sandbox) error {
	if sb == nil {
		return unavailable()
	}
	project, err := s.project(ctx, user, projectID)
	if err != nil {
		return err
	}
	spaces, err := s.store.Spaces(ctx, []string{project.ID})
	if err != nil {
		return err
	}
	var checks []sandboxgw.Worktree
	for _, sp := range spaces {
		// An interrupted removal can have already removed some members.
		if sp.RemovalID != "" {
			continue
		}
		if len(sp.Repos) == 0 && sp.Ready && sp.ID != project.DefaultSpaceID {
			checks = append(checks, sandboxgw.Worktree{SpaceID: sp.ID})
		}
		for _, member := range sp.Repos {
			if !member.Ready {
				continue
			}
			tree, err := treeOf(project, sp, member)
			if err != nil {
				return err
			}
			checks = append(checks, tree)
		}
	}
	if err := sb.ValidateWorktrees(ctx, checks); err != nil {
		return err
	}
	// Startup supplies credentials for the initial clones. A cold restore
	// also needs repositories that were added through subsequent workspaces.
	ready := installed(spaces)
	for _, sp := range spaces {
		if sp.ID == project.DefaultSpaceID && len(ready) > len(sp.Repos) {
			return s.refreshGit(ctx, project, sb, ready, "")
		}
	}
	return nil
}

func (s *Service) pair(ctx context.Context, project store.Project, spaceID string, in api.ReviewInput) (sandboxgw.WorktreePair, error) {
	var pair sandboxgw.WorktreePair
	if spaceID == "" || spaceID == project.DefaultSpaceID || in.TargetID == "" || spaceID == in.TargetID || in.RepositoryID == "" {
		return pair, invalid("select a different target for the repository")
	}
	for _, item := range []struct {
		id   string
		dest *sandboxgw.Worktree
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
	out, err := sb.MergeWorktree(ctx, pair, sandboxgw.WorktreeReview{HeadSHA: in.HeadSHA, TargetSHA: in.TargetSHA, Branch: in.Branch, TargetBranch: in.TargetBranch})
	if err != nil {
		return api.MergeResult{}, conflict("cannot merge. Check both working trees and review again")
	}
	return api.MergeResult{Merged: !out.Conflict, Conflict: out.Conflict, SHA: out.SHA}, nil
}
