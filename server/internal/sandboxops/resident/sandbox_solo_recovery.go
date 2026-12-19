package resident

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox/api/storage"

	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// EnsureSoloRunning is the turn admission barrier. It depends only on the
// project's compute allocation, never on an arbitrary chat's profile or status.
func (s *Service) EnsureSoloRunning(ctx context.Context, id uint) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	unlock, err := s.lockSoloRecovery(ctx, id)
	if err != nil {
		return err
	}
	defer unlock()
	sb, _, err := s.ensureRunningLocked(ctx, id)
	if err != nil {
		return prompts.APIError(http.StatusServiceUnavailable, prompts.ErrorsSandboxRecoveryFailed, prompts.Args{"Detail": err})
	}
	if err := s.waitProjectBridge(ctx, sb); err != nil {
		// Workspace restoration has committed. Retry readiness without
		// extracting the archive a second time over newer edits.
		sandboxrecords.NewRecords(s.db).RecordBridgePending(id, truncErr(err))
		return prompts.APIError(http.StatusServiceUnavailable, prompts.ErrorsSandboxBridgeNotReady, prompts.Args{"Detail": err})
	}
	return nil
}

func (s *Service) waitProjectBridge(ctx context.Context, sb *sandbox.Sandbox) error {
	if sb == nil {
		return errors.New("project guest is unavailable")
	}
	if s.soloBridgeReady != nil {
		return s.soloBridgeReady(ctx, sb)
	}
	return sandbox.WaitForACPReady(ctx, sb.Host, sb.Port, sb.Password, 120*time.Second)
}

// RecoverSoloSandboxes retries durable queued work. Saved projects with no
// pending turns stay asleep until an explicit access.
func (s *Service) RecoverSoloSandboxes(ctx context.Context) {
	s.startup.RetryStarts(ctx)
	if s.soloBusy == nil || s.mgr == nil {
		return
	}
	rows, err := sandboxrecords.NewRecords(s.db).RecoveringResidents()
	if err != nil {
		return
	}
	for i := range rows {
		row := &rows[i]
		if ctx.Err() != nil {
			return
		}
		if row.CleanupPending || row.ProjectID == nil || !s.soloBusy(row.ID) || row.Status == models.SandboxStatusSaving || row.Status == models.SandboxStatusResuming {
			continue
		}
		if s.EnsureSoloRunning(ctx, row.ID) == nil {
			s.invokeSoloRecoveredHook(row.ID)
		}
	}
}

func (s *Service) RunSoloRecovery(ctx context.Context, retryQueues func()) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.RecoverSoloSandboxes(ctx)
			s.observeProjectPauses(ctx)
			if ctx.Err() == nil && retryQueues != nil {
				retryQueues()
			}
		}
	}
}

func (s *Service) observeProjectPauses(ctx context.Context) {
	if s.mgr == nil {
		return
	}
	records := sandboxrecords.NewRecords(s.db)
	rows, err := records.RunningResidents()
	if err != nil {
		return
	}
	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}
		if row.ProjectID == nil || row.CleanupPending {
			continue
		}
		status, err := s.mgr.ProbeStatus(ctx, row.Name)
		if err != nil || (status != string(models.SandboxObservationStopped) && status != string(models.SandboxObservationExited)) {
			continue
		}
		release, err := s.lockSoloRecovery(ctx, row.ID)
		if err != nil {
			return
		}
		// A turn may have resumed this project while we were waiting.
		again, err := s.mgr.ProbeStatus(ctx, row.Name)
		if err == nil && again == status && records.RecordPaused(row.ID, row.Name) {
			s.disconnectSessions(row.ID)
			s.invokeSoloPausedHook(row.ID)
		}
		release()
	}
}
