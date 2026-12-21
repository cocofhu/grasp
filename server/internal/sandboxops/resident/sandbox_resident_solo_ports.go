package resident

import (
	"context"
	"io"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/soloflow"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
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

// Resume failure changes the session even when a pause was already reported.
func (s *Service) SetSoloResumeFailedHook(fn func(sessionID string)) {
	s.mu.Lock()
	s.soloOnResumeFailed = fn
	s.mu.Unlock()
}

func (s *Service) invokeSoloResumeFailedHook(id string) {
	s.mu.Lock()
	fn := s.soloOnResumeFailed
	s.mu.Unlock()
	if fn != nil {
		fn(id)
	}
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
	s.mu.Lock()
	live := s.live[id]
	s.mu.Unlock()
	if live != nil && live.sb != nil {
		return live.sb, nil
	}
	row, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	return s.mgr.AttachNoEnsure(ctx, row.Name)
}

// soloRouteOps keeps the workspace-preserving operation separate from session
// selection. The Solo FIFO invokes it only before a new turn starts.
type soloRouteOps interface {
	SwitchTool(context.Context, *sandbox.Sandbox, sandbox.Spec, []string) error
	Ready(context.Context, *sandbox.Sandbox) error
	Connect(context.Context, *sandbox.Sandbox, []sandbox.MCPServerSpec, lang.Tag) (*sandbox.ACPClient, error)
}

// soloResidentPorts uses the Solo-specific policy while manipulating the shared resident.
type soloRecovery interface {
	EnsureSoloRunning(context.Context, uint) error
	RecoverSoloSandboxes(context.Context)
	RunSoloRecovery(context.Context, func())
	ReleaseVanishedSoloSandboxes(context.Context)
	ResumeSolo(context.Context, uint) (bool, error)
}

type soloResidentRecords interface {
	ClaimStoppedRelease(context.Context, uint) error
	SandboxSessionStatus(uint) (models.SoloStatus, error)
	OwnsSandbox(uint, string) bool
	RecoverSandboxSession(string, uint) (sandboxrecord.SoloRecoverySession, error)
	MarkSandboxSessionReset(uint)
	PrepareManualSandboxStop(context.Context, uint) (func() bool, error)
}

type soloResidentPorts struct {
	records      soloResidentRecords
	recovery     soloRecovery
	align        func(context.Context, uint, agentapi.Agent, *sandboxapi.RouteSelection) (bool, error)
	useAgent     func(context.Context, uint, string, lang.Tag) (bool, error)
	open         func(context.Context, soloflow.SoloSandboxOptions) (*sandboxrecord.Resident, error)
	workflowEnv  func(context.Context, string) ([]models.EnvEntry, bool, error)
	appliedAgent func(*sandboxrecord.Resident, *liveSandbox, agentapi.Agent) (agentapi.Agent, error)
	platformMCP  func(*sandboxrecord.Resident) []sandbox.MCPServerSpec
	reconcile    func(context.Context, *sandboxrecord.Resident, map[string]bool, map[string]bool)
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
