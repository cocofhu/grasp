package gateway

import (
	"context"
	_ "embed"
	"errors"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
)

//go:embed worktree_removal.py
var worktreeRemovalScript string

// RemoveWorktrees checks the entire selection before touching any checkout.
// Git keeps all branch refs. Only retries accept already removed checkouts.
func (s *Sandbox) RemoveWorktrees(ctx context.Context, spaces []worktree.Removal, checkOnly bool) error {
	var complete bool
	err := s.worktreeCommand(ctx, "remove", struct {
		Spaces    []worktree.Removal `json:"spaces"`
		CheckOnly bool               `json:"checkOnly"`
		Caches    []string           `json:"caches"`
	}{spaces, checkOnly, WorkspaceArchiveExcludes}, &complete)
	if err == nil && !complete {
		return errors.New("incomplete worktree removal")
	}
	return err
}
