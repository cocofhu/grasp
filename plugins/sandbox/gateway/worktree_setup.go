package gateway

import (
	"context"
	_ "embed"
	"errors"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
)

//go:embed worktree_setup.py
var worktreeSetupScript string

// PopulateWorktree copies selected ignored files before making a checkout
// available. Retries never replace a destination the user has already edited.
func (s *Sandbox) PopulateWorktree(ctx context.Context, tree worktree.Tree) (worktree.SetupResult, error) {
	var out worktree.SetupResult
	err := s.worktreeCommand(ctx, "setup", tree, &out)
	return out, err
}

// RunWorktreeSetup executes only in the validated linked checkout on the guest.
func (s *Sandbox) RunWorktreeSetup(ctx context.Context, tree worktree.Tree, script string) (worktree.SetupResult, error) {
	var out struct {
		Failed *bool  `json:"failed"`
		Log    string `json:"log"`
	}
	err := s.worktreeCommand(ctx, "runSetup", struct {
		worktree.Tree
		Script string `json:"script"`
	}{tree, script}, &out)
	if err != nil {
		return worktree.SetupResult{}, err
	}
	if out.Failed == nil {
		return worktree.SetupResult{}, errors.New("missing worktree setup outcome")
	}
	return worktree.SetupResult{Failed: *out.Failed, Log: out.Log}, nil
}
