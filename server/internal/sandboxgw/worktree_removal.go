package sandboxgw

import (
	"context"
	_ "embed"
	"errors"
)

//go:embed worktree_removal.py
var worktreeRemovalScript string

// WorkspaceRemoval only lists verified members of a workspace. Anything else
// present in its directory is user data and prevents removal.
type WorkspaceRemoval struct {
	SpaceID      string     `json:"space"`
	Trees        []Worktree `json:"trees"`
	AllowMissing bool       `json:"allowMissing"`
}

// RemoveWorktrees checks the entire selection before touching any checkout.
// Git keeps all branch refs. Only retries accept already removed checkouts.
func (s *Sandbox) RemoveWorktrees(ctx context.Context, spaces []WorkspaceRemoval, checkOnly bool) error {
	var complete bool
	err := s.worktreeCommand(ctx, "remove", struct {
		Spaces    []WorkspaceRemoval `json:"spaces"`
		CheckOnly bool               `json:"checkOnly"`
		Caches    []string           `json:"caches"`
	}{spaces, checkOnly, WorkspaceArchiveExcludes}, &complete)
	if err == nil && !complete {
		return errors.New("incomplete worktree removal")
	}
	return err
}
