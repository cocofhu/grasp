package resident

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox/api/storage"
)

const workspaceLease = 90 * time.Second

// The caller holds the local recovery lock while taking a lease. A project
// reader keeps it until Git or setup finishes, even after dropping that lock.
func (s *Service) holdWorkspace(ctx context.Context, id uint, exclusive bool) (string, func(), error) {
	records := sandboxrecords.NewRecords(s.db)
	owner := uuid.NewString()
	if err := records.AcquireWorkspace(ctx, id, owner, exclusive, workspaceLease); err != nil {
		return "", nil, err
	}
	return owner, s.keepLease(ctx, id, owner), nil
}

func (s *Service) keepLease(ctx context.Context, id uint, owner string) func() {
	records := sandboxrecords.NewRecords(s.db)
	lifetime := context.WithoutCancel(ctx)
	renew, stop := context.WithCancel(lifetime)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(workspaceLease / 3)
		defer ticker.Stop()
		for {
			select {
			case <-renew.Done():
				return
			case <-ticker.C:
				attempt, cancel := context.WithTimeout(renew, workspaceLease/3)
				err := records.RenewWorkspace(attempt, id, owner, workspaceLease)
				cancel()
				if err != nil && renew.Err() == nil {
					log.Warn().Err(err).Uint("sandbox", id).Msg("renew workspace lease")
				}
			}
		}
	}()
	return sync.OnceFunc(func() {
		stop()
		<-done
		cleanup, cancel := context.WithTimeout(lifetime, 5*time.Second)
		defer cancel()
		if err := records.ReleaseWorkspace(cleanup, id, owner); err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			log.Warn().Err(err).Uint("sandbox", id).Msg("release workspace lease")
		}
	})
}
