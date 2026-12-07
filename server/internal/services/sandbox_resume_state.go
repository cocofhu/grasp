package services

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// EnsureRunning restores the newest successful point before publishing a
// running environment. It never falls back to an older point on corruption.
func (s *SandboxService) EnsureRunning(ctx context.Context, id uint) (*sandbox.Sandbox, bool, error) {
	unlock, err := s.lockSoloRecovery(ctx, id)
	if err != nil {
		return nil, false, err
	}
	defer unlock()
	return s.ensureRunningLocked(ctx, id)
}

func (s *SandboxService) ensureRunningLocked(ctx context.Context, id uint) (*sandbox.Sandbox, bool, error) {
	row, err := s.Get(id)
	if err != nil {
		return nil, false, err
	}
	if row.CleanupPending || row.Status == models.SandboxStatusDeleting {
		return nil, false, errors.New("sandbox cancellation cleanup is in progress")
	}
	if row.RecoveryPhase == models.SandboxRecoveryPhaseReleasing {
		if err := s.finishSavedRelease(ctx, row); err != nil {
			return nil, false, fmt.Errorf("complete saved sandbox release: %w", err)
		}
		row.Status, row.RecoveryPhase = models.SandboxStatusStopped, models.SandboxRecoveryPhaseUnset
	}
	status, err := s.mgr.ProbeStatus(ctx, row.Name)
	if err != nil {
		return nil, false, err
	}
	if row.Status == models.SandboxStatusSaving && status == string(models.SandboxObservationRunning) {
		// A failed/interrupted save never replaced this original workload. Its
		// files may have changed since the archive; do not extract that archive
		// over the still-running guest when the status endpoint recovers.
		if err := s.db.Model(&models.Sandbox{}).Where("id = ? AND status = ?", id, models.SandboxStatusSaving).Updates(map[string]any{"status": models.SandboxStatusRunning, "error": ""}).Error; err != nil {
			return nil, false, err
		}
		row.Status = models.SandboxStatusRunning
	}
	if row.Status == models.SandboxStatusRunning && status == string(models.SandboxObservationRunning) {
		sb, err := s.mgr.AttachNoEnsure(ctx, row.Name)
		if err == nil {
			sb.Password = row.Token
			s.TouchActivity(id)
		}
		return sb, true, err
	}
	if status == string(models.SandboxObservationNotFound) {
		if _, saved := latestRecoveryPoint(row); row.RecoveryKind != models.SandboxRecoveryKindFiles || !saved {
			return nil, false, ErrSoloSandboxGone
		}
		// A failed cold Create can leave the durable gateway record/spec but no
		// workload. The latest file archive can safely retry StartPrepared; a
		// truly missing gateway record still fails its required Get below.
	}
	if row.Purpose == models.SandboxPurposeSolo && (status == string(models.SandboxObservationStopped) || status == string(models.SandboxObservationExited)) {
		s.invokeSoloPausedHook(row.ID)
	}
	kind := row.RecoveryKind
	if kind == models.SandboxRecoveryKindUnset {
		kind, err = s.mgr.RecoveryKind(ctx, row.Name)
		if err != nil {
			return nil, false, err
		}
	}
	point, hasPoint := latestRecoveryPoint(row)
	if row.RecoveryKind == models.SandboxRecoveryKindFiles && !hasPoint {
		return nil, false, errors.New("saved workspace recovery point is missing")
	}
	// A provider-paused snapshot resumes through Start's native recovery
	// contract. Repeating Stop here can create another snapshot or prune history;
	// only the persisted releasing intent above authorizes a Stop retry.
	if kind == models.SandboxRecoveryKindFiles && hasPoint {
		if err := s.verifyRecoveryPoint(ctx, point); err != nil {
			return nil, false, err
		}
	}
	var prepared *sandbox.Spec
	if kind == models.SandboxRecoveryKindFiles && hasPoint && status != string(models.SandboxObservationRunning) {
		spec, err := s.prepareRecoveryInputs(row)
		if err != nil {
			return nil, false, fmt.Errorf("prepare saved sandbox configuration: %w", err)
		}
		prepared = &spec
		defer func() { _ = os.RemoveAll(spec.ConfigHome) }()
	}
	release, err := s.reserveSandbox(id)
	if err != nil {
		return nil, false, err
	}
	keepReservation := false
	defer func() { release(keepReservation) }()
	s.teardownLive(id)
	// From this point an external start may allocate a guest even if its reply
	// or our final DB commit fails. Only a confirmed stopped observation below
	// may release the slot; reservation rollback is no longer safe.
	keepReservation = true
	var sb *sandbox.Sandbox
	if status == string(models.SandboxObservationRunning) {
		sb, err = s.mgr.AttachNoEnsure(ctx, row.Name)
	} else if prepared != nil {
		sb, err = s.mgr.ResumePrepared(ctx, row.Name, *prepared)
	} else {
		sb, err = s.mgr.Resume(ctx, row.Name)
	}
	if err == nil && kind == models.SandboxRecoveryKindFiles && hasPoint {
		err = s.restoreWorkspace(ctx, sb, point)
	}
	if errors.Is(err, sandbox.ErrPausePending) {
		keepReservation = false // the provider is still saving, no resume admitted
		return nil, false, err
	}
	if err != nil {
		observed, probeErr := s.mgr.ProbeStatus(ctx, row.Name)
		failedStatus := "error"
		if probeErr == nil && (observed == string(models.SandboxObservationStopped) || observed == string(models.SandboxObservationExited)) {
			failedStatus = "stopped"
		}
		_ = s.db.Model(&models.Sandbox{}).Where("id = ?", id).Updates(map[string]any{"status": failedStatus, "error": failureText(s.rowLanguage(row), prompts.NewError(prompts.StatusRestoreIncompleteKept, prompts.Args{"Detail": err}))}).Error
		return nil, false, err
	}
	sb.Password = row.Token
	now := time.Now()
	if err = s.db.Model(&models.Sandbox{}).Where("id = ?", id).Updates(map[string]any{
		"status": models.SandboxStatusRunning, "error": "", "last_active_at": now, "model_active_at": now,
		"host": sb.Host, "acp_port": sb.Port, "code_server_port": sb.CodeServerPort,
		"model_binding_fingerprint": row.ModelBindingFingerprint, "git_bindings_fingerprint": row.GitBindingsFingerprint,
	}).Error; err != nil {
		return nil, false, err
	}
	return sb, kind == models.SandboxRecoveryKindSnapshot, nil
}
