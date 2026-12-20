package gateway

import (
	"context"
	_ "embed"

	"github.com/cocofhu/grasp/internal/worktree"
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
	var out worktree.SetupResult
	err := s.worktreeCommand(ctx, "runSetup", struct {
		worktree.Tree
		Script string `json:"script"`
	}{tree, script}, &out)
	return out, err
}
