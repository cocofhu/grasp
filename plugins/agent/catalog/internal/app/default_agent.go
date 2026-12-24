package app

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
	"github.com/cocofhu/grasp/plugins/agent/catalog/internal/store"
)

// EnsureDefaultAgent seeds a new installation once. Repeated bootstrap never
// rewrites an existing profile or user instructions.
func (s *AgentService) EnsureDefaultAgent(seed func() Agent) error {
	if s.versions != nil {
		if s.Exists(profile.DefaultAgentName) {
			return nil
		}
		err := s.versions.Edit(func(root string) error { return s.at(root).EnsureDefaultAgent(seed) })
		if errors.Is(err, store.ErrConflict) && s.Exists(profile.DefaultAgentName) {
			return nil
		}
		return err
	}
	unlock, err := s.lockCatalog()
	if err != nil {
		return err
	}
	defer unlock()
	dir := filepath.Join(s.root, profile.DefaultAgentName)
	if _, err := os.Lstat(dir); err == nil {
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return s.saveUnlocked(seed())
}
