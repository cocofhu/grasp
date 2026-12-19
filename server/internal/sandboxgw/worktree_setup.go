package sandboxgw

import (
	"context"
	_ "embed"
)

//go:embed worktree_setup.py
var worktreeSetupScript string

type SetupResult struct {
	Copied int    `json:"copied"`
	Log    string `json:"log"`
	Failed bool   `json:"failed"`
}

// PopulateWorktree copies selected ignored files before making a checkout
// available. Retries never replace a destination the user has already edited.
func (s *Sandbox) PopulateWorktree(ctx context.Context, tree Worktree) (SetupResult, error) {
	var out SetupResult
	err := s.worktreeCommand(ctx, "setup", tree, &out)
	return out, err
}

// RunWorktreeSetup executes only in the validated linked checkout on the guest.
func (s *Sandbox) RunWorktreeSetup(ctx context.Context, tree Worktree, script string) (SetupResult, error) {
	var out SetupResult
	err := s.worktreeCommand(ctx, "runSetup", struct {
		Worktree
		Script string `json:"script"`
	}{tree, script}, &out)
	return out, err
}
