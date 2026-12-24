package resident

import (
	"context"
	"sync"
)

func (s *Service) lockSandboxRecovery(ctx context.Context, id uint) (func(), error) {
	return acquireLock(ctx, &s.sandboxRecoveryLocks, id)
}

func (s *Service) lockChat(ctx context.Context, id string) (func(), error) {
	return acquireLock(ctx, &s.chatLocks, id)
}

func acquireLock(ctx context.Context, locks *sync.Map, id any) (func(), error) {
	value, _ := locks.LoadOrStore(id, make(chan struct{}, 1))
	lock := value.(chan struct{})
	select {
	case lock <- struct{}{}:
		return func() { <-lock }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
