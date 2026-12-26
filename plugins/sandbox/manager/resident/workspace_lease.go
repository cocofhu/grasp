package resident

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

const workspaceLease = 90 * time.Second

// The caller holds the local recovery lock while taking a lease. A project
// reader keeps it until Git or setup finishes, even after dropping that lock.
func (s *Service) holdWorkspace(ctx context.Context, id uint, exclusive bool) (string, func(), error) {
	return s.watchWorkspace(ctx, id, exclusive, nil)
}

// Losing the heartbeat cancels in-flight gateway requests. Every new
// external mutation also checks the durable lease at the call site.
func (s *Service) holdWriter(ctx context.Context, id uint) (context.Context, string, func(), error) {
	work, cancel := context.WithCancel(ctx)
	owner, release, err := s.watchWorkspace(work, id, true, cancel)
	if err != nil {
		cancel()
		return nil, "", nil, err
	}
	return work, owner, func() { cancel(); release() }, nil
}

func (s *Service) watchWorkspace(ctx context.Context, id uint, exclusive bool, lost context.CancelFunc) (string, func(), error) {
	records := sandboxrecords.NewRecords(s.db)
	owner := uuid.NewString()
	if err := records.AcquireWorkspace(ctx, id, owner, exclusive, workspaceLease); err != nil {
		return "", nil, err
	}
	return owner, keepLease(ctx, records, id, owner, lost, nil, workspaceLease), nil
}

type leaseHeartbeat interface {
	RenewWorkspace(ctx context.Context, id uint, owner string, ttl time.Duration) error
	ReleaseWorkspace(ctx context.Context, id uint, owner string) error
}

func keepLease(ctx context.Context, records leaseHeartbeat, id uint, owner string, lost context.CancelFunc, renewed func(time.Time) error, ttl time.Duration) func() {
	lifetime := context.WithoutCancel(ctx)
	renew, stop := context.WithCancel(lifetime)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(ttl / 3)
		defer ticker.Stop()
		for {
			select {
			case <-renew.Done():
				return
			case <-ticker.C:
				started := time.Now()
				attempt, cancel := context.WithTimeout(renew, ttl/3)
				err := records.RenewWorkspace(attempt, id, owner, ttl)
				cancel()
				if err == nil && renewed != nil && renew.Err() == nil {
					err = renewed(started)
				}
				if err != nil && renew.Err() == nil {
					log.Warn().Err(err).Uint("sandbox", id).Msg("renew workspace lease")
					if lost != nil {
						lost()
						return
					}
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
