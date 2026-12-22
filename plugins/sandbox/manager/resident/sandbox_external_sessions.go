package resident

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// AcquireExternalSession marks a user connection (for example a local IDE
// over the SSH gateway) that is using sandbox id. While any is open the
// sandbox is not idle-reclaimed or memory-trimmed. When the last one closes,
// the idle interval restarts from that moment. The returned release is safe
// to call more than once. A failed registration returns nil.
func (s *Service) AcquireExternalSession(id uint) (release func()) {
	release, err := s.acquireExternalSession(context.Background(), id)
	if err != nil {
		log.Warn().Err(err).Uint("sandbox", id).Msg("could not register external session")
		return nil
	}
	return release
}

func (s *Service) acquireExternalSession(ctx context.Context, id uint) (func(), error) {
	if s == nil || id == 0 {
		return func() {}, nil
	}
	var unpin func()
	if s.db != nil {
		owner := uuid.NewString()
		if err := sandboxrecords.NewRecords(s.db).AcquireExternal(ctx, id, owner, workspaceLease); err != nil {
			return nil, err
		}
		unpin = s.keepLease(ctx, id, owner, nil, workspaceLease)
	}
	s.mu.Lock()
	if s.externalSessions == nil {
		s.externalSessions = map[uint]int{}
	}
	s.externalSessions[id]++
	s.mu.Unlock()
	return sync.OnceFunc(func() {
		if unpin != nil {
			unpin()
		}
		s.releaseExternalSession(id)
	}), nil
}

func (s *Service) releaseExternalSession(id uint) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.externalSessions[id] <= 1 {
		delete(s.externalSessions, id)
		if s.externalEnded == nil {
			s.externalEnded = map[uint]time.Time{}
		}
		s.externalEnded[id] = time.Now()
		return
	}
	s.externalSessions[id]--
}

// ExternalSessions reports how many connections this controller holds.
func (s *Service) ExternalSessions(id uint) int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.externalSessions[id]
}

func (s *Service) externalBusy(id uint) bool {
	return s.ExternalSessions(id) > 0
}

func (s *Service) externalInUse(row *sandboxrecord.Resident) bool {
	return s.externalBusy(row.ID) || row.WorkspaceLeases.ExternalCount(time.Now()) > 0
}
