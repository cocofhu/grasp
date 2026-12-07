package services

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

const soloRecoveryTimeout = 2 * time.Minute

// reconcileSoloSandbox only observes on boot. Cold resumes run after HTTP is
// serving bootstrap/MCP, before the persisted message queues are restored.
func (s *SandboxService) reconcileSoloSandbox(ctx context.Context, row *models.Sandbox, tracked, correlated map[string]bool) {
	if s.soloSessionClosed(row) {
		s.destroyLocalSandbox(ctx, row)
		return
	}
	tracked[row.Name], correlated[row.Name] = true, true
	if s.soloSessionStopped(row) {
		return // resumed only on request; a missing resource is restored from backup
	}
	status, err := s.mgr.ProbeStatus(ctx, row.Name)
	if sandbox.GatewayRecordMissing(err) {
		// A process can exit after Create but before adopting the gateway id.
		// Find the correlated resident instead of treating it as an orphan.
		managed, listErr := s.mgr.ListManaged(ctx)
		if listErr == nil {
			for _, candidate := range managed {
				if candidate.Labels[sandbox.CorrelationNameKey()] == row.Name {
					if updateErr := s.db.Model(row).Update("name", candidate.ID).Error; updateErr == nil {
						row.Name = candidate.ID
						tracked[row.Name] = true
						status, err = s.mgr.ProbeStatus(ctx, row.Name)
					}
					break
				}
			}
		}
	}
	if err == nil && status == string(models.SandboxObservationNotFound) {
		// This is a successful live-driver observation, not an HTTP 404 or a
		// failed probe. The data-bearing resource is already absent.
		s.destroyLocalSandbox(ctx, row)
		delete(tracked, row.Name)
		delete(correlated, row.Name)
		return
	}
	if err == nil && status == string(models.SandboxObservationRunning) {
		var sb *sandbox.Sandbox
		sb, err = s.mgr.AttachNoEnsure(ctx, row.Name)
		if err == nil {
			err = s.recordSoloRecovered(row, sb)
			if err == nil {
				return
			}
		}
	}
	if err == nil {
		err = fmt.Errorf("sandbox status=%s; waiting for recovery", status)
	}
	s.recordSoloRecoveryFailure(row.ID, err)
}

func (s *SandboxService) soloSessionClosed(row *models.Sandbox) bool {
	var session models.SoloSession
	return row.ThreadID != "" && s.db.First(&session, "id = ?", row.ThreadID).Error == nil &&
		session.Status == models.SoloStatusClosed
}

func (s *SandboxService) recordSoloRecovered(row *models.Sandbox, sb *sandbox.Sandbox) error {
	if err := s.db.Model(&models.Sandbox{}).Where("id = ?", row.ID).Updates(map[string]any{
		"status": models.SandboxStatusRunning, "error": "",
		"host": sb.Host, "acp_port": sb.Port, "code_server_port": sb.CodeServerPort,
	}).Error; err != nil {
		return err
	}
	s.mu.Lock()
	fn := s.soloOnRecovered
	s.mu.Unlock()
	if fn != nil {
		fn(row.ID)
	}
	return nil
}

func (s *SandboxService) recordSoloRecoveryFailure(id uint, err error) {
	if errors.Is(err, sandbox.ErrPausePending) {
		return
	}
	s.db.Model(&models.Sandbox{}).Where("id = ?", id).Updates(map[string]any{
		// A user-facing error must not erase a durable save/resume intent or
		// reacquire quota for a workload whose release was already confirmed.
		"status": gorm.Expr("CASE WHEN status IN ? OR cleanup_pending = ? THEN status ELSE ? END",
			[]string{"saving", "resuming", "stopped", "deleting"}, true, "error"),
		"error": failureText(s.Language(id), prompts.NewError(prompts.StatusRecoveryPending, prompts.Args{"Detail": err})),
	})
	log.Warn().Err(err).Uint("sandbox", id).Msg("solo recovery deferred; workspace retained")
}

// EnsureSoloRunning recovers the same sandbox, or leaves its data and binding
// intact on failure. It is also called before a new Solo turn, so a later
// dockerd restart does not require restarting Grasp or recreating the session.
func (s *SandboxService) EnsureSoloRunning(ctx context.Context, id uint) error {
	ctx, cancel := context.WithTimeout(ctx, soloRecoveryTimeout)
	defer cancel()
	unlock, err := s.lockSoloRecovery(ctx, id)
	if err != nil {
		return err
	}
	defer unlock()
	row, err := s.Get(id)
	if err != nil {
		return err
	}
	if row.Purpose != models.SandboxPurposeSolo {
		return fmt.Errorf("sandbox is not a Solo sandbox")
	}
	if s.soloSessionClosed(row) {
		return errSoloClosed
	}
	if s.soloSessionStopped(row) {
		return errSoloStopped
	}
	sb, warm, err := s.ensureRunningLocked(ctx, id)
	if err != nil {
		s.recordSoloRecoveryFailure(id, err)
		return prompts.APIError(http.StatusServiceUnavailable, prompts.ErrorsSandboxRecoveryFailed, prompts.Args{"Detail": err})
	}
	if !warm {
		s.db.Model(&models.SoloSession{}).Where("sandbox_id = ?", id).Update("resume_context_pending", true)
	}
	if err := s.waitSoloBridge(ctx, row, sb); err != nil {
		// Workspace restoration has already committed. A delayed bridge must
		// not make the next attempt extract an older archive over this guest.
		s.db.Model(&models.Sandbox{}).Where("id = ?", id).Update("error", failureText(s.rowLanguage(row), prompts.NewError(prompts.StatusBridgePending, prompts.Args{"Detail": err})))
		return prompts.APIError(http.StatusServiceUnavailable, prompts.ErrorsSandboxRecoveryFailed, prompts.Args{"Detail": err})
	}

	if s.soloSessionClosed(row) {
		return errSoloClosed
	}
	return s.recordSoloRecovered(row, sb)
}

func (s *SandboxService) waitSoloBridge(ctx context.Context, row *models.Sandbox, sb *sandbox.Sandbox) error {
	if sb == nil {
		return nil
	}
	if sb.Password == "" {
		sb.Password = row.Token
	}
	if s.soloBridgeReady != nil {
		return s.soloBridgeReady(ctx, sb)
	}
	if err := sandbox.WaitForACPReady(ctx, sb.Host, sb.Port, sb.Password, soloRecoveryTimeout); err != nil {
		return prompts.APIError(http.StatusServiceUnavailable, prompts.ErrorsSandboxBridgeNotReady, prompts.Args{"Detail": err})
	}
	return nil
}

// RecoverSoloSandboxes retries residents whose recovery was deferred. Active
// creation owns creating/pulling rows and has not necessarily adopted a gateway
// id yet. Startup reconciliation marks interrupted creation for recovery.
// Run once before restoring queues, then periodically; failures never become TTLs.
func (s *SandboxService) RecoverSoloSandboxes(ctx context.Context) {
	var rows []models.Sandbox
	if err := s.db.Where("purpose = ? AND status NOT IN ?", models.SandboxPurposeSolo,
		[]string{string(models.SandboxStatusRunning), string(models.SandboxStatusCreating), string(models.SandboxStatusPulling)}).Find(&rows).Error; err != nil {
		return
	}
	var wg sync.WaitGroup
	defer wg.Wait()
	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}
		if row.CleanupPending || row.Status == models.SandboxStatusSaving || row.Status == models.SandboxStatusResuming {
			continue
		}
		// Successful idle saves stay asleep until explicit access or a durable
		// queued turn requests work. A background reconciler must not undo TTL.
		if row.RecoveryKind != models.SandboxRecoveryKindUnset && (s.soloBusy == nil || !s.soloBusy(row.ID)) {
			continue
		}
		wg.Go(func() { _ = s.EnsureSoloRunning(ctx, row.ID) })
	}
}

func (s *SandboxService) lockSoloRecovery(ctx context.Context, id uint) (func(), error) {
	value, _ := s.soloRecoveryLocks.LoadOrStore(id, make(chan struct{}, 1))
	lock := value.(chan struct{})
	select {
	case lock <- struct{}{}:
		return func() { <-lock }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *SandboxService) RunSoloRecovery(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.RecoverSoloSandboxes(ctx)
			s.ReleaseVanishedSoloSandboxes(ctx)
		}
	}
}

// ReleaseVanishedSoloSandboxes checks residents still recorded as running. A
// provider can kill an idle guest on expiry without telling Grasp; a confirmed
// absence is released like any missing resident so the session reports it. A
// guest the provider paused is reported to the session and left for
// EnsureSoloRunning on its next use.
func (s *SandboxService) ReleaseVanishedSoloSandboxes(ctx context.Context) {
	var rows []models.Sandbox
	if err := s.db.Where("purpose = ? AND status = ?", models.SandboxPurposeSolo, models.SandboxStatusRunning).Find(&rows).Error; err != nil {
		return
	}
	for i := range rows {
		if ctx.Err() != nil {
			return
		}
		s.releaseIfVanished(ctx, &rows[i])
	}
}

func (s *SandboxService) releaseIfVanished(ctx context.Context, row *models.Sandbox) {
	if s.soloSessionClosed(row) || s.soloSessionStopped(row) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, soloRecoveryTimeout)
	defer cancel()
	unlock, err := s.lockSoloRecovery(ctx, row.ID)
	if err != nil {
		return
	}
	status, err := s.mgr.ProbeStatus(ctx, row.Name)
	unlock()
	if err != nil {
		return
	}
	switch status {
	case string(models.SandboxObservationExited), string(models.SandboxObservationStopped):
		s.invokeSoloPausedHook(row.ID)
		return
	case string(models.SandboxObservationNotFound):
	default:
		return
	}
	if row.RecoveryKind != models.SandboxRecoveryKindUnset || len(row.RecoveryPoints) > 0 {
		s.recordSoloRecoveryFailure(row.ID, ErrSoloSandboxGone)
		return
	}
	log.Warn().Uint("sandbox", row.ID).Str("name", row.Name).Msg("solo sandbox no longer exists at the provider; releasing it")
	s.destroyLocalSandbox(ctx, row)
}
