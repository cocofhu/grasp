package app

import (
	"context"
	"errors"
	"hash/maphash"
	"os"
	"sync"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent/catalog/internal/store"
)

// Open loads the installation's profiles and shared rules into disposable
// checkouts. Only SQL heads and verified object bytes survive a restart.
func Open(db *gorm.DB, options Options) (*AgentService, *SharedAgentService, error) {
	profiles, err := store.New(db, "profiles")
	if err != nil {
		return nil, nil, err
	}
	shared, err := store.New(db, "shared")
	if err != nil {
		_ = profiles.Close()
		return nil, nil, err
	}
	options.Shared = &SharedAgentService{versions: shared}
	s := New("", options)
	s.versions = profiles
	return s, options.Shared, nil
}

func (s *AgentService) Close(context.Context) error {
	if s.versions == nil {
		return nil
	}
	return errors.Join(s.versions.Close(), s.shared.versions.Close())
}

func (s *AgentService) at(root string) *AgentService {
	copy := *s
	copy.versions = nil
	copy.root = root
	copy.vcs = NewWorkspaceVcsService(root)
	return &copy
}

func (s *AgentService) view() (*AgentService, error) {
	if s.versions == nil {
		return s, nil
	}
	root, err := s.versions.View()
	if err != nil {
		return nil, err
	}
	return s.at(root), nil
}

func reportRead(err error) {
	log.Error().Err(err).Msg("load agent catalog snapshot")
}

func editProfile[T any](s *AgentService, change func(*AgentService) (T, error)) (T, error) {
	var value T
	err := s.versions.Edit(func(root string) error {
		var err error
		value, err = change(s.at(root))
		return err
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return value, nil
}

// Serialize operations on the same temporary worktree inside this process.
// Cross-node arbitration is performed exclusively by the SQL head update.
var checkoutLocks [128]sync.Mutex
var checkoutSeed = maphash.MakeSeed()

func lockCheckout(root string) (func(), error) {
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	mu := &checkoutLocks[maphash.String(checkoutSeed, root)%uint64(len(checkoutLocks))]
	mu.Lock()
	return mu.Unlock, nil
}
func (s *AgentService) lockCatalog() (func(), error) { return lockCheckout(s.root) }
