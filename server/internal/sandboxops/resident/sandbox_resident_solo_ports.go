package resident

import (
	"context"
	"io"

	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// SetSoloSandboxDestroyHook registers a callback for purpose=solo teardown,
// so sessions whose sandbox was removed elsewhere stop showing as running.
func (s *Service) SetSoloSandboxDestroyHook(fn func(sandboxID uint)) {
	s.mu.Lock()
	s.soloOnDestroy = fn
	s.mu.Unlock()
}

func (s *Service) SetSoloSandboxRecoveredHook(fn func(sandboxID uint)) {
	s.mu.Lock()
	s.soloOnRecovered = fn
	s.mu.Unlock()
}

// SetSoloSandboxPausedHook registers a callback for running residents the
// provider paused (exited/stopped) without a user stop.
func (s *Service) SetSoloSandboxPausedHook(fn func(sandboxID uint)) {
	s.mu.Lock()
	s.soloOnPaused = fn
	s.mu.Unlock()
}

func (s *Service) invokeSoloPausedHook(id uint) {
	s.mu.Lock()
	fn := s.soloOnPaused
	s.mu.Unlock()
	if fn != nil {
		fn(id)
	}
}

func (s *Service) invokeSoloDestroyHook(id uint) {
	s.mu.Lock()
	fn := s.soloOnDestroy
	s.mu.Unlock()
	if fn != nil {
		fn(id)
	}
}

// ErrSoloSandboxGone means the stopped sandbox resource no longer exists, so
// its workspace must come from the backup archive.
var ErrSoloSandboxGone = sandboxapi.ErrSoloSandboxGone

// soloHandle returns an SSH handle to a running Solo sandbox.
func (s *Service) soloHandle(ctx context.Context, id uint) (*sandbox.Sandbox, error) {
	row, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	sb, err := s.mgr.AttachNoEnsure(ctx, row.Name)
	if err != nil {
		return nil, err
	}
	sb.Password = row.Token
	return sb, nil
}

// residentRecoveryArchives performs archive I/O while Sandbox holds the lock
// and owns the record callback.
type residentRecoveryArchives interface {
	Save(context.Context, uint, *[]models.SandboxRecoveryPoint, func(context.Context) (io.ReadCloser, error), func([]models.SandboxRecoveryPoint) error) error
	Verify(context.Context, models.SandboxRecoveryPoint) error
	Prune(context.Context, *[]models.SandboxRecoveryPoint, int, func([]models.SandboxRecoveryPoint) error) error
	Restore(context.Context, func(context.Context, io.Reader) error, models.SandboxRecoveryPoint) error
}

func (s *Service) invokeSoloRecoveredHook(id uint) {
	s.mu.Lock()
	fn := s.soloOnRecovered
	s.mu.Unlock()
	if fn != nil {
		fn(id)
	}
}
