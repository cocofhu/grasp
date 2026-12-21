package resident

import (
	"context"

	"github.com/cocofhu/grasp/internal/sandboxops"
)

func (s *Service) lockSoloRecovery(ctx context.Context, id uint) (func(), error) {
	value, _ := s.soloRecoveryLocks.LoadOrStore(id, make(chan struct{}, 1))
	lock := value.(chan struct{})
	select {
	case lock <- struct{}{}:
		return func() { <-lock }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *Service) claimSoloTransition(ctx context.Context, id uint) (func(), error) {
	return sandboxops.SoloTransition(s.db, id).Claim(ctx)
}

func (s *Service) claimSoloRestore(ctx context.Context, id uint) (context.Context, func(), error) {
	return sandboxops.SoloTransition(s.db, id).ClaimContext(ctx)
}
