package resident

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/gateway"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox/api/storage"
)

// Wake restores the project and verifies bridge readiness for all its chats.
func (s *Service) Wake(ctx context.Context, id uint) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	unlock, err := s.lockSandboxRecovery(ctx, id)
	if err != nil {
		return err
	}
	defer unlock()
	sb, _, err := s.ensureRunningLocked(ctx, id)
	if err != nil {
		if errors.Is(err, gateway.ErrPausePending) {
			return apperr.Wrap(err, http.StatusServiceUnavailable, apperr.PausePending, "sandbox is saving a snapshot", nil)
		}
		return prompts.APIError(http.StatusServiceUnavailable, prompts.ErrorsSandboxRecoveryFailed, prompts.Args{"Detail": err})
	}
	if err := s.waitProjectBridge(ctx, sb); err != nil {
		// Workspace restoration has committed. Retry readiness without
		// extracting the archive a second time over newer edits.
		sandboxrecords.NewRecords(s.db).RecordBridgePending(id, truncErr(err))
		return prompts.APIError(http.StatusServiceUnavailable, prompts.ErrorsSandboxBridgeNotReady, prompts.Args{"Detail": err})
	}
	s.MarkModelActivity(id)
	return nil
}

func (s *Service) waitProjectBridge(ctx context.Context, sb *gateway.Sandbox) error {
	if sb == nil {
		return errors.New("project guest is unavailable")
	}
	if s.conversationBridgeReady != nil {
		return s.conversationBridgeReady(ctx, sb)
	}
	return gateway.WaitForACPReady(ctx, sb.Host, sb.Port, sb.Password, 120*time.Second)
}

// RecoverProjectSandboxes retries durable queued work. Saved projects with no
// pending turns stay asleep until an explicit access.
func (s *Service) RecoverProjectSandboxes(ctx context.Context) {
	s.startup.RetryStarts(ctx)
	if s.conversationBusy == nil || s.mgr == nil {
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
		if row.CleanupPending || row.ProjectID == nil || !s.conversationBusy(row.ID) || row.Status == models.SandboxStatusSaving || row.Status == models.SandboxStatusResuming {
			continue
		}
		if s.Wake(ctx, row.ID) == nil {
			s.invokeConversationRecoveredHook(row.ID)
		}
	}
}

func (s *Service) RunProjectRecovery(ctx context.Context, retryQueues func()) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.RecoverProjectSandboxes(ctx)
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
		if err == nil && status == string(models.SandboxObservationRunning) && len(row.PendingChatReleases) > 0 {
			s.retryChatReleases(ctx, &row)
			continue
		}
		if err != nil || (status != string(models.SandboxObservationStopped) && status != string(models.SandboxObservationExited)) {
			continue
		}
		release, err := s.lockSandboxRecovery(ctx, row.ID)
		if err != nil {
			return
		}
		// A turn may have resumed this project while we were waiting.
		again, err := s.mgr.ProbeStatus(ctx, row.Name)
		if err == nil && again == status && records.RecordPaused(row.ID, row.Name) {
			s.disconnectSessions(row.ID)
			s.invokeConversationPausedHook(row.ID)
		}
		release()
	}
}
