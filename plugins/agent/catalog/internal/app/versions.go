package app

import (
	"context"
	"hash/maphash"
	"os"
	"sync"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent/catalog/internal/store"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

// Open loads the installation's profiles into a disposable checkout.
// Only SQL heads and verified object bytes survive a restart.
func Open(db *gorm.DB, options Options) (*AgentService, error) {
	profiles, err := store.New(db, "profiles")
	if err != nil {
		return nil, err
	}
	profiles.EnableProfileCache(database.TenantID(db), options.RedisURL)
	s := New("", options)
	s.versions = profiles
	return s, nil
}

func (s *AgentService) Close(context.Context) error {
	if s.versions == nil {
		return nil
	}
	return s.versions.Close()
}

func (s *AgentService) at(root string) *AgentService {
	copy := *s
	copy.versions = nil
	copy.checkout = true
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

func (s *AgentService) lockCatalog() (func(), error) {
	// Versions owns the lifetime of its checkouts. A delayed reader must
	// never recreate a released tree after the service has shut down.
	if !s.checkout {
		if err := os.MkdirAll(s.root, 0700); err != nil {
			return nil, err
		}
	}
	mu := &checkoutLocks[maphash.String(checkoutSeed, s.root)%uint64(len(checkoutLocks))]
	mu.Lock()
	return mu.Unlock, nil
}
