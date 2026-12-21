package soloflow

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/solo"
	"github.com/rs/zerolog/log"
)

const soloRecoveryTimeout = 2 * time.Minute

// ResidentRecovery observes and recovers the guest of a persisted Solo session.
type ResidentRecovery struct {
	Records  *sandboxrecords.Records
	Sessions *solo.Records
	Closed   error
	Stopped  error

	Gateway        func() *sandbox.Manager
	LaunchActive   func(context.Context, string) (bool, error)
	Get            func(uint) (*sandboxrecord.Resident, error)
	EnsureRunning  func(context.Context, uint) (*sandbox.Sandbox, bool, error)
	EnsureLocked   func(context.Context, uint) (*sandbox.Sandbox, bool, error)
	Lock           func(context.Context, uint) (func(), error)
	Busy           func(uint) bool
	Paused         func(uint)
	Recovered      func(uint)
	Drop           func(context.Context, *sandboxrecord.Resident)
	Language       func(uint) lang.Tag
	RowLanguage    func(*sandboxrecord.Resident) lang.Tag
	RenderFailure  func(lang.Tag, error) string
	BridgeOverride func() func(context.Context, *sandbox.Sandbox) error
}

// Reconcile only observes on boot. Cold resumes run after HTTP is
// serving bootstrap/MCP, before the persisted message queues are restored.
func (s ResidentRecovery) Reconcile(ctx context.Context, row *sandboxrecord.Resident, tracked, correlated map[string]bool) {
	tracked[row.Name], correlated[row.Name] = true, true
	if openingResident(row) {
		if !s.canRecoverLaunch(ctx, row) {
			return
		}
		if row.RecoveryPhase == models.SandboxRecoveryPhasePreparing {
			// BeginLaunch must commit before Create can reach the gateway.
			s.Drop(ctx, row)
			return
		}
	}
	if s.soloSessionClosed(row) {
		s.Drop(ctx, row)
		return
	}
	if s.soloSessionStopped(row) {
		return // resumed only on request; a missing resource is restored from backup
	}
	status, err := s.Gateway().ProbeStatus(ctx, row.Name)
	if sandbox.GatewayRecordMissing(err) && row.RecoveryPhase != models.SandboxRecoveryPhaseAdopted {
		// A process can exit after Create but before adopting the gateway id.
		// Find the correlated resident instead of treating it as an orphan.
		actual, listErr := s.Gateway().CorrelatedID(ctx, row.Name)
		if listErr == nil && actual != "" {
			if updateErr := s.Records.AdoptResidentName(row, actual); updateErr != nil {
				return
			}
			row.Name, row.RecoveryPhase = actual, models.SandboxRecoveryPhaseAdopted
			tracked[row.Name] = true
			status, err = s.Gateway().ProbeStatus(ctx, row.Name)
		} else if listErr == nil && row.RecoveryPhase == models.SandboxRecoveryPhaseLaunching {
			s.Drop(ctx, row)
			return
		}
	}
	if err == nil && status == string(models.SandboxObservationNotFound) {
		// This is a successful live-driver observation, not an HTTP 404 or a
		// failed probe. The data-bearing resource is already absent.
		s.Drop(ctx, row)
		delete(tracked, row.Name)
		delete(correlated, row.Name)
		return
	}
	if err == nil && status == string(models.SandboxObservationRunning) {
		var sb *sandbox.Sandbox
		sb, err = s.Gateway().AttachNoEnsure(ctx, row.Name)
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

func (s ResidentRecovery) soloSessionClosed(row *sandboxrecord.Resident) bool {
	if row.ThreadID == "" {
		return false
	}
	status, err := s.Sessions.RecoverySessionStatus(row.ThreadID)
	return err == nil && status == models.SoloStatusClosed
}

func (s ResidentRecovery) recordSoloRecovered(row *sandboxrecord.Resident, sb *sandbox.Sandbox) error {
	endpoint := sandboxapi.ResidentEndpoint{Host: sb.Host, ACPPort: sb.Port, CodeServerPort: sb.CodeServerPort}
	if err := s.Records.RecordSoloRecovered(row.ID, endpoint); err != nil {
		return err
	}
	s.Recovered(row.ID)
	return nil
}

func (s ResidentRecovery) recordSoloRecoveryFailure(id uint, err error) {
	if errors.Is(err, sandbox.ErrPausePending) {
		return
	}
	message := s.RenderFailure(s.Language(id), prompts.NewError(prompts.StatusRecoveryPending, prompts.Args{"Detail": err}))
	s.Records.RecordSoloRecoveryFailure(id, message)
	log.Warn().Err(err).Uint("sandbox", id).Msg("solo recovery deferred; workspace retained")
}

// EnsureSoloRunning recovers the same sandbox, or leaves its data and binding
// intact on failure. It is also called before a new Solo turn, so a later
// dockerd restart does not require restarting Grasp or recreating the session.
func (s ResidentRecovery) EnsureSoloRunning(ctx context.Context, id uint) error {
	ctx, cancel := context.WithTimeout(ctx, soloRecoveryTimeout)
	defer cancel()
	unlock, err := s.Lock(ctx, id)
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
		return s.Closed
	}
	if s.soloSessionStopped(row) {
		return s.Stopped
	}
	sb, warm, err := s.EnsureLocked(ctx, id)
	if err != nil {
		s.recordSoloRecoveryFailure(id, err)
		return prompts.APIError(http.StatusServiceUnavailable, prompts.ErrorsSandboxRecoveryFailed, prompts.Args{"Detail": err})
	}
	if !warm {
		s.Sessions.MarkSandboxResumeContext(id)
	}
	if err := s.waitSoloBridge(ctx, row, sb); err != nil {
		// Workspace restoration has already committed. A delayed bridge must
		// not make the next attempt extract an older archive over this guest.
		message := s.RenderFailure(s.RowLanguage(row), prompts.NewError(prompts.StatusBridgePending, prompts.Args{"Detail": err}))
		s.Records.RecordBridgePending(id, message)
		return prompts.APIError(http.StatusServiceUnavailable, prompts.ErrorsSandboxRecoveryFailed, prompts.Args{"Detail": err})
	}

	if s.soloSessionClosed(row) {
		return s.Closed
	}
	return s.recordSoloRecovered(row, sb)
}

func (s ResidentRecovery) waitSoloBridge(ctx context.Context, row *sandboxrecord.Resident, sb *sandbox.Sandbox) error {
	if sb == nil {
		return nil
	}
	if sb.Password == "" {
		sb.Password = row.Token
	}
	if ready := s.BridgeOverride(); ready != nil {
		return ready(ctx, sb)
	}
	if err := sandbox.WaitForACPReady(ctx, sb.Host, sb.Port, sb.Password, soloRecoveryTimeout); err != nil {
		return prompts.APIError(http.StatusServiceUnavailable, prompts.ErrorsSandboxBridgeNotReady, prompts.Args{"Detail": err})
	}
	return nil
}

func openingResident(row *sandboxrecord.Resident) bool {
	return row.RecoveryPhase == models.SandboxRecoveryPhasePreparing ||
		row.RecoveryPhase == models.SandboxRecoveryPhaseLaunching ||
		row.RecoveryPhase == models.SandboxRecoveryPhaseAdopted
}

func (s ResidentRecovery) canRecoverLaunch(ctx context.Context, row *sandboxrecord.Resident) bool {
	// Only provisional names identify live launch registrations. Once
	// adopted, the name is the gateway ID.
	if row.RecoveryPhase != models.SandboxRecoveryPhaseAdopted {
		active, err := s.LaunchActive(ctx, row.Name)
		if err != nil || active {
			return false
		}
	}
	// A peer may have completed or cancelled the launch since the scan.
	fresh, err := s.Records.Get(row.ID)
	return err == nil && !fresh.CleanupPending && fresh.Name == row.Name &&
		fresh.RecoveryPhase == row.RecoveryPhase && fresh.Status == row.Status
}

// RecoverSoloSandboxes retries residents whose recovery was deferred,
// including launches whose owner was still registered at startup.
// Run once before restoring queues, then periodically; failures never become TTLs.
func (s ResidentRecovery) RecoverSoloSandboxes(ctx context.Context) {
	rows, err := s.Records.SoloRecovering()
	if err != nil {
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
		if openingResident(&row) {
			s.Reconcile(ctx, &row, map[string]bool{}, map[string]bool{})
			continue
		}
		// Successful idle saves stay asleep until explicit access or a durable
		// queued turn requests work. A background reconciler must not undo TTL.
		if row.RecoveryKind != models.SandboxRecoveryKindUnset && (!s.Busy(row.ID)) {
			continue
		}
		wg.Go(func() { _ = s.EnsureSoloRunning(ctx, row.ID) })
	}
}

func (s ResidentRecovery) RunSoloRecovery(ctx context.Context, retryQueues func()) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.RecoverSoloSandboxes(ctx)
			s.ReleaseVanishedSoloSandboxes(ctx)
			if ctx.Err() == nil {
				retryQueues()
			}
		}
	}
}

// ReleaseVanishedSoloSandboxes checks residents still recorded as running. A
// provider can kill an idle guest on expiry without telling Grasp; a confirmed
// absence is released like any missing resident so the session reports it. A
// guest the provider paused is reported to the session and left for
// EnsureSoloRunning on its next use.
func (s ResidentRecovery) ReleaseVanishedSoloSandboxes(ctx context.Context) {
	rows, err := s.Records.SoloRunning()
	if err != nil {
		return
	}
	for i := range rows {
		if ctx.Err() != nil {
			return
		}
		s.releaseIfVanished(ctx, &rows[i])
	}
}

func (s ResidentRecovery) releaseIfVanished(ctx context.Context, row *sandboxrecord.Resident) {
	if s.soloSessionClosed(row) || s.soloSessionStopped(row) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, soloRecoveryTimeout)
	defer cancel()
	unlock, err := s.Lock(ctx, row.ID)
	if err != nil {
		return
	}
	status, err := s.Gateway().ProbeStatus(ctx, row.Name)
	unlock()
	if err != nil {
		return
	}
	switch status {
	case string(models.SandboxObservationExited), string(models.SandboxObservationStopped):
		s.Paused(row.ID)
		return
	case string(models.SandboxObservationNotFound):
	default:
		return
	}
	if row.RecoveryKind != models.SandboxRecoveryKindUnset || len(row.RecoveryPoints) > 0 {
		s.recordSoloRecoveryFailure(row.ID, sandboxapi.ErrSoloSandboxGone)
		return
	}
	log.Warn().Uint("sandbox", row.ID).Str("name", row.Name).Msg("solo sandbox no longer exists at the provider; releasing it")
	s.Drop(ctx, row)
}

// ResumeSolo restores the common sandbox recovery point, then reconnects the
// Solo resident. Process memory survives only with a snapshot provider.
func (s ResidentRecovery) ResumeSolo(ctx context.Context, id uint) (bool, error) {
	sb, warm, err := s.EnsureRunning(ctx, id)
	if err != nil {
		return false, err
	}
	row, err := s.Get(id)
	if err != nil {
		return false, err
	}
	if !warm {
		s.Sessions.MarkSandboxResumeContext(id)
	}
	return warm, s.recordSoloRecovered(row, sb)
}

// soloSessionStopped keeps background recovery from starting a sandbox the
// user stopped.
func (s ResidentRecovery) soloSessionStopped(row *sandboxrecord.Resident) bool {
	if row.ThreadID == "" {
		return false
	}
	status, err := s.Sessions.RecoverySessionStatus(row.ThreadID)
	return err == nil && (status == models.SoloStatusStopped || status == models.SoloStatusStopping)
}
