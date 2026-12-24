package resident

import (
	"context"
	"io"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
)

// SetConversationSandboxDestroyHook notifies every conversation attached to a removed project sandbox.
func (s *Service) SetConversationSandboxDestroyHook(fn func(sandboxID uint)) {
	s.mu.Lock()
	s.conversationOnDestroy = fn
	s.mu.Unlock()
}

func (s *Service) SetConversationSandboxRecoveredHook(fn func(sandboxID uint)) {
	s.mu.Lock()
	s.conversationOnRecovered = fn
	s.mu.Unlock()
}

// SetConversationSandboxPausedHook registers a callback for running residents the
// provider paused (exited/stopped) without a user stop.
func (s *Service) SetConversationSandboxPausedHook(fn func(sandboxID uint)) {
	s.mu.Lock()
	s.conversationOnPaused = fn
	s.mu.Unlock()
}

func (s *Service) invokeConversationPausedHook(id uint) {
	s.mu.Lock()
	fn := s.conversationOnPaused
	s.mu.Unlock()
	if fn != nil {
		fn(id)
	}
}

func (s *Service) invokeConversationDestroyHook(id uint) {
	s.mu.Lock()
	fn := s.conversationOnDestroy
	s.mu.Unlock()
	if fn != nil {
		fn(id)
	}
}

// conversationHandle returns an SSH handle to a running project sandbox.
func (s *Service) conversationHandle(ctx context.Context, id uint) (*gateway.Sandbox, error) {
	row, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	sb, err := s.mgr.Attach(ctx, row.Name)
	if err != nil {
		return nil, err
	}
	sb.Password = row.Token
	return sb, nil
}

// residentRecoveryArchives performs archive I/O while Sandbox holds the lock
// and owns the record callback.
type residentRecoveryArchives interface {
	Save(context.Context, uint, *[]sandboxrecord.RecoveryPoint, func(context.Context) (io.ReadCloser, error), func([]sandboxrecord.RecoveryPoint) error) error
	Verify(context.Context, sandboxrecord.RecoveryPoint) error
	Prune(context.Context, *[]sandboxrecord.RecoveryPoint, int, func([]sandboxrecord.RecoveryPoint) error) error
	Restore(context.Context, func(context.Context, io.Reader) error, sandboxrecord.RecoveryPoint) error
}

func (s *Service) invokeConversationRecoveredHook(id uint) {
	s.mu.Lock()
	fn := s.conversationOnRecovered
	s.mu.Unlock()
	if fn != nil {
		fn(id)
	}
}
