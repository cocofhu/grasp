package services

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/textutil"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

// ErrSandboxAbsent means this run node has no sandbox row, or the container is
// not running and the row is not still creating or pulling. Handlers answer
// HTTP 200 with found:false so the browser does not log a failed fetch.
var ErrSandboxAbsent = sandboxapi.ErrSandboxAbsent

type runResidents interface {
	Begin(sandboxapi.RunRegistration) error
	Register(sandboxapi.RunRegistration)
	SetKeepAlive(string, bool) error
	KeepAlive(models.SandboxPurpose, uint, string) bool
	Cancel(context.Context, string) error
}

func (s *SandboxService) BeginRunRegistration(info sandboxapi.RunRegistration) error {
	return s.runResidents.Begin(info)
}

func (s *SandboxService) RegisterRunRegistration(info sandboxapi.RunRegistration) {
	s.runResidents.Register(info)
}

func (s *SandboxService) activateRunSandbox(name, replaced string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if replaced != "" && replaced != name {
		delete(s.runActive, replaced)
	}
	s.runActive[name] = true
}

func (s *SandboxService) deactivateRunSandbox(name string) {
	s.mu.Lock()
	delete(s.runActive, name)
	s.mu.Unlock()
}

// RetireRunSandbox marks task completion and starts the shared idle interval.
func (s *SandboxService) RetireRunSandbox(name string) {
	if name == "" {
		return
	}
	ctx := context.Background()
	if s.changes != nil {
		var row models.Sandbox
		if s.db.Where("name = ?", name).Take(&row).Error == nil {
			s.archiveWorkspaceChanges(ctx, &row, nil)
		}
	}
	s.archiveLog(ctx, name)
	s.deactivateRunSandbox(name)
	s.MarkModelActivityByName(name)
}

// ParkRunSandbox releases execution ownership while waiting for human input.
// The workflow and its latest recovery point remain persisted indefinitely.
func (s *SandboxService) ParkRunSandbox(name string) {
	s.deactivateRunSandbox(name)
	s.MarkModelActivityByName(name)
}

// SetRunKeepAlive turns automatic idle reclaim off or back on for a run's
// sandboxes. Turning it back on restarts their full idle interval.
func (s *SandboxService) SetRunKeepAlive(runID string, on bool) error {
	return s.runResidents.SetKeepAlive(runID, on)
}

// AcquireRunSandbox serializes new work with idle save/resume. Reference
// counts protect a shared sandbox when another node is still executing.
func (s *SandboxService) AcquireRunSandbox(ctx context.Context, name string) (func(), error) {
	row, err := sandboxrecords.NewRecords(s.db).ByName(name)
	if err != nil {
		return nil, err
	}
	unlock, err := s.lockSoloRecovery(ctx, row.ID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if _, _, err := s.ensureRunningLocked(ctx, row.ID); err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.runTasks[name]++
	delete(s.runActive, name)
	s.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			s.runTasks[name]--
			if s.runTasks[name] <= 0 {
				delete(s.runTasks, name)
			}
			s.mu.Unlock()
			s.MarkModelActivity(row.ID)
		})
	}, nil
}

// ResumeRunSandbox returns the retained environment before a workflow reply.
// found=false means no recovery environment exists; transient errors never
// authorize destroying a saved environment and silently creating a new one.
func (s *SandboxService) ResumeRunSandbox(ctx context.Context, runID, nodeID string) (*sandbox.Sandbox, bool, bool, error) {
	row, err := sandboxrecords.ReadRunNode(s.db, runID, nodeID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, false, nil
	}
	if err != nil {
		return nil, true, false, err
	}
	sb, warm, err := s.EnsureRunning(ctx, row.ID)
	return sb, true, warm, err
}

func (s *SandboxService) CancelRunSandboxes(ctx context.Context, runID string) error {
	return s.runResidents.Cancel(ctx, runID)
}

// ArchiveRunSandboxLogs best-effort archives live logs for every per-run node
// sandbox still recorded for runID. Returns how many containers were archived
// and, when none could be captured, the note that says why.
func (s *SandboxService) ArchiveRunSandboxLogs(ctx context.Context, runID string) (archived int, degradeNote prompts.Key) {
	if s == nil || runID == "" {
		return 0, prompts.RunFailureLogNoService
	}
	if ctx == nil {
		ctx = context.Background()
	}
	rows, err := sandboxrecords.NewRecords(s.db).ForRun(runID)
	if err != nil {
		return 0, prompts.RunFailureLogQueryFailed
	}
	if len(rows) == 0 {
		return 0, prompts.RunFailureLogNoSandbox
	}
	for _, row := range rows {
		s.archiveLog(ctx, row.Name)
		if s.hasArchivedLog(row.Name) {
			archived++
		}
	}
	if archived == 0 {
		return 0, prompts.RunFailureLogEmpty
	}
	return archived, ""
}

func (s *SandboxService) hasArchivedLog(name string) bool {
	if name == "" || s == nil || s.db == nil {
		return false
	}
	content, err := s.ReadSandboxArchivedLog(name)
	return err == nil && strings.TrimSpace(content) != ""
}

// UnregisterRunSandbox clears a per-run node sandbox record once the runtime
// provider tears down its container. Cleanup intent and archive keys remain
// durable until provider API and archive deletions succeed. Host garbage
// collection belongs to the provider. Implements runtime.SandboxRegistry.
func (s *SandboxService) UnregisterRunSandbox(name string) {
	if name == "" {
		return
	}
	// Archive the raw container logs before the provider removes the container,
	// so the startup/exec output (e.g. a failed git clone) survives for
	// post-mortem troubleshooting even after the sandbox is gone.
	s.archiveLog(context.Background(), name)
	s.deactivateRunSandbox(name)
	row, err := sandboxrecords.NewRecords(s.db).ByName(name)
	if err != nil {
		return
	}
	if err := s.CancelSandbox(context.Background(), row.ID); err != nil {
		log.Warn().Err(err).Str("name", name).Msg("run cleanup retained for retry")
	}
}

// archiveLog captures a container's combined stdout/stderr and upserts it into
// the sandbox_logs table (keyed by container name), copying run/node/profile
// attribution from the live sandbox row when present. Best-effort: a container
// that is already gone (empty output) is skipped so we never clobber a prior
// good snapshot with an empty one. Read failures are logged and skipped — they
// must not block teardown.
func (s *SandboxService) archiveLog(ctx context.Context, name string) {
	if name == "" {
		return
	}
	out, err := s.mgr.Logs(ctx, name, 5000)
	if err != nil {
		log.Warn().Err(err).Str("name", name).Msg("archive sandbox log: read failed")
		return
	}
	if strings.TrimSpace(out) == "" {
		return
	}
	// Cap stored size to keep the DB lean while preserving the tail (where
	// failures usually surface).
	const maxBytes = 256 * 1024
	if len(out) > maxBytes {
		out = textutil.TruncateTailBytes(out, maxBytes, "…(truncated)…\n")
	}
	if err := sandboxrecords.NewRecords(s.db).SaveArchive(name, out); err != nil {
		log.Warn().Err(err).Str("name", name).Msg("archive sandbox log failed")
	}
}
