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
	"github.com/cocofhu/grasp/internal/sandboxops"
	"github.com/cocofhu/grasp/internal/solo"
	"github.com/rs/zerolog/log"
)

const (
	soloRecoveryTimeout = 2 * time.Minute
	// Startup scans residents before serving bootstrap. A bridge that is
	// still starting gets another probe on the next periodic sweep.
	adoptionProbeTimeout = 3 * time.Second
)

// ErrSoloReconnectPending leaves a restored guest available for another
// bridge check without requiring another manual resume.
var ErrSoloReconnectPending = errors.New("solo reconnect pending")

// ResidentRecovery observes and recovers the guest of a persisted Solo session.
type ResidentRecovery struct {
	Records  *sandboxrecords.Records
	Sessions *solo.Records
	Closed   error
	Stopped  error

	Gateway        func() *sandbox.Manager
	ClaimResume    func(context.Context, uint) (context.Context, func(), error)
	LaunchActive   func(context.Context, string) (bool, error)
	Get            func(uint) (*sandboxrecord.Resident, error)
	EnsureLocked   func(context.Context, *sandboxrecord.Resident) (*sandbox.Sandbox, bool, error)
	Lock           func(context.Context, uint) (func(), error)
	Busy           func(uint) bool
	Paused         func(uint)
	Recovered      func(uint)
	ResumeFailed   func(string)
	Drop           func(context.Context, *sandboxrecord.Resident)
	Language       func(uint) lang.Tag
	RowLanguage    func(*sandboxrecord.Resident) lang.Tag
	RenderFailure  func(lang.Tag, error) string
	BridgeOverride func() func(context.Context, *sandbox.Sandbox) error
}

// Reconcile observes guests at startup and retries interrupted launches.
// Cold resumes wait until HTTP is serving bootstrap and MCP.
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
	status, proceed, err := s.probeResident(ctx, row, tracked)
	if !proceed {
		if err != nil {
			log.Warn().Err(err).Uint("sandbox", row.ID).Msg("Solo launch lookup deferred")
		}
		return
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
			var commitErr error
			if openingResident(row) {
				// Adoption found a gateway endpoint, but the original worker
				// may have exited before the bridge accepted connections.
				probe, cancel := context.WithTimeout(ctx, adoptionProbeTimeout)
				commitErr = s.reconnectSolo(probe, row, sb, false)
				cancel()
			} else {
				commitErr = s.recordSoloRecovered(row, sb, false)
			}
			if commitErr != nil {
				// A failed commit is not evidence of a failed guest. Keep
				// the adoption retryable and never undo a peer's transition.
				log.Warn().Err(commitErr).Uint("sandbox", row.ID).Msg("Solo recovery observation not committed")
			}
			return
		}
	}
	if err == nil {
		err = fmt.Errorf("sandbox status=%s; waiting for recovery", status)
	}
	s.recordSoloRecoveryFailure(row, err)
}

// probeResident resolves a reservation left between Create and recording
// the gateway ID. Keep unresolved legacy launches in the periodic scan.
func (s ResidentRecovery) probeResident(ctx context.Context, row *sandboxrecord.Resident, tracked map[string]bool) (string, bool, error) {
	// Older control planes publish no launch registration. Inspect the
	// gateway before the driver so an image pull finishing between the
	// two reads cannot make an earlier not_found look definitive.
	if legacyOpening(row) || row.RecoveryPhase == models.SandboxRecoveryPhaseAdopted {
		pending, lookupErr := s.Gateway().Provisioning(ctx, row.Name)
		if pending || (lookupErr != nil && !sandbox.GatewayRecordMissing(lookupErr)) {
			return "", false, lookupErr
		}
	}
	status, err := s.Gateway().ProbeStatus(ctx, row.Name)
	if sandbox.GatewayRecordMissing(err) && row.RecoveryPhase != models.SandboxRecoveryPhaseAdopted {
		actual, listErr := s.Gateway().CorrelatedID(ctx, row.Name)
		switch {
		case listErr != nil:
			err = listErr
		case actual != "":
			if pending, lookupErr := s.Gateway().Provisioning(ctx, actual); lookupErr != nil || pending {
				return "", false, lookupErr
			}
			if updateErr := s.Records.AdoptResidentName(row, actual); updateErr != nil {
				return "", false, updateErr
			}
			row.Name, row.RecoveryPhase = actual, models.SandboxRecoveryPhaseAdopted
			tracked[row.Name] = true
			status, err = s.Gateway().ProbeStatus(ctx, row.Name)
		case row.RecoveryPhase == models.SandboxRecoveryPhaseLaunching:
			s.Drop(ctx, row)
			return "", false, nil
		}
	}
	if err != nil && legacyOpening(row) {
		// The name may still be provisional. Retry the lookup on the next
		// sweep instead of trying to resume a guest under that name.
		return "", false, err
	}
	return status, true, err
}

func (s ResidentRecovery) soloSessionClosed(row *sandboxrecord.Resident) bool {
	if row.ThreadID == "" {
		return false
	}
	status, err := s.Sessions.RecoverySessionStatus(row.ThreadID, row.ID)
	return err == nil && status == models.SoloStatusClosed
}

func (s ResidentRecovery) recordSoloRecovered(row *sandboxrecord.Resident, sb *sandbox.Sandbox, resumed bool) error {
	endpoint := sandboxapi.ResidentEndpoint{Host: sb.Host, ACPPort: sb.Port, CodeServerPort: sb.CodeServerPort}
	if err := s.Records.RecordSoloRecovered(row, endpoint, resumed); err != nil {
		return err
	}
	s.Recovered(row.ID)
	return nil
}

func (s ResidentRecovery) recordSoloRecoveryFailure(row *sandboxrecord.Resident, err error) {
	if errors.Is(err, sandbox.ErrPausePending) || errors.Is(err, sandboxapi.ErrRestoreClaimLost) {
		return
	}
	message := s.RenderFailure(s.Language(row.ID), prompts.NewError(prompts.StatusRecoveryPending, prompts.Args{"Detail": err}))
	s.Records.RecordSoloRecoveryFailure(row, message)
	log.Warn().Err(err).Uint("sandbox", row.ID).Msg("solo recovery deferred; workspace retained")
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
	sb, warm, err := s.EnsureLocked(ctx, row)
	if err != nil {
		if !sandbox.GatewayRecordMissing(err) || !s.retryLegacyAdoption(ctx, row) {
			s.recordSoloRecoveryFailure(row, err)
		}
		return prompts.APIError(http.StatusServiceUnavailable, prompts.ErrorsSandboxRecoveryFailed, prompts.Args{"Detail": err})
	}
	// EnsureLocked commits the running state before the bridge check.
	row.Status = models.SandboxStatusRunning
	if row.RecoveryPhase == models.SandboxRecoveryPhaseReleasing {
		row.RecoveryPhase = models.SandboxRecoveryPhaseUnset
	}
	if !warm {
		s.Sessions.MarkSandboxResumeContext(id)
	}
	return s.reconnectSolo(ctx, row, sb, false)
}

func (s ResidentRecovery) reconnectSolo(ctx context.Context, row *sandboxrecord.Resident, sb *sandbox.Sandbox, resumed bool) error {
	err := s.waitSoloBridge(ctx, row, sb)
	if lost := s.checkAttempt(ctx, row.ID); lost != nil {
		return lost
	}
	if err != nil {
		// Workspace restoration has already committed. A delayed bridge must
		// not make the next attempt extract an older archive over this guest.
		message := s.RenderFailure(s.RowLanguage(row), prompts.NewError(prompts.StatusBridgePending, prompts.Args{"Detail": err}))
		s.Records.RecordBridgePending(row, message, resumed)
		return prompts.APIError(http.StatusServiceUnavailable, prompts.ErrorsSandboxRecoveryFailed, prompts.Args{"Detail": err})
	}

	if s.soloSessionClosed(row) {
		return s.Closed
	}
	return s.recordSoloRecovered(row, sb, resumed)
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

// A pre-upgrade list outage can leave just an error and a provisional
// name. On a confirmed gateway 404, pin the real ID for the next pass.
func (s ResidentRecovery) retryLegacyAdoption(ctx context.Context, row *sandboxrecord.Resident) bool {
	if row.Status != models.SandboxStatusError || row.RecoveryPhase != models.SandboxRecoveryPhaseUnset ||
		row.Host != "" || row.ACPPort != 0 || row.RecoveryKind != models.SandboxRecoveryKindUnset || len(row.RecoveryPoints) != 0 {
		return false
	}
	actual, err := s.Gateway().CorrelatedID(ctx, row.Name)
	if err != nil || actual == "" {
		return false
	}
	if pending, lookupErr := s.Gateway().Provisioning(ctx, actual); pending || lookupErr != nil {
		return true
	}
	return s.Records.AdoptResidentName(row, actual) == nil
}

func legacyOpening(row *sandboxrecord.Resident) bool {
	return row.RecoveryPhase == models.SandboxRecoveryPhaseUnset &&
		(row.Status == models.SandboxStatusCreating || row.Status == models.SandboxStatusPulling)
}

func openingResident(row *sandboxrecord.Resident) bool {
	return legacyOpening(row) || row.RecoveryPhase == models.SandboxRecoveryPhasePreparing ||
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
	starting, err := s.Sessions.RecoverySessions(false)
	if err != nil {
		return
	}
	var ids []uint
	resumes := make(map[uint]*models.SoloSession)
	for i := range starting {
		session := &starting[i]
		if session.SandboxID != 0 {
			ids = append(ids, session.SandboxID)
			resumes[session.SandboxID] = session
		}
	}
	rows, err := s.Records.SoloRecovering(ids)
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
			wg.Go(func() { s.Reconcile(ctx, &row, map[string]bool{}, map[string]bool{}) })
			continue
		}
		if session, ok := resumes[row.ID]; ok && resumePending(&row, session.ID) {
			wg.Go(func() { s.retryResume(ctx, session) })
			continue
		}
		if row.Status == models.SandboxStatusRunning {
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

// retryResume completes a durable resume request after the worker exits,
// including the gap between restoring the guest and recording its reconnect.
func (s ResidentRecovery) retryResume(ctx context.Context, session *models.SoloSession) {
	id := session.SandboxID
	owned, release, err := s.ClaimResume(ctx, id)
	if err != nil {
		return
	}
	defer release()
	ctx = WithResumeAttempt(owned, *session)
	row, err := s.Get(id)
	if err != nil || !resumePending(row, session.ID) || !s.Sessions.ResumePending(session) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, soloRecoveryTimeout)
	defer cancel()
	if _, err := s.ResumeSolo(ctx, id); err != nil {
		if s.checkAttempt(ctx, id) != nil {
			return
		}
		if errors.Is(err, sandboxapi.ErrSoloSandboxGone) || errors.Is(err, sandboxapi.ErrArchiveMissing) || errors.Is(err, sandboxapi.ErrArchiveChecksum) {
			// A confirmed loss or checksum mismatch requires user action.
			// Keep transient gateway and store failures retryable.
			detail := err
			if errors.Is(err, sandboxapi.ErrSoloSandboxGone) || errors.Is(err, sandboxapi.ErrArchiveMissing) {
				detail = prompts.NewError(prompts.StatusResumeNoPoint, nil)
			}
			message := s.RenderFailure(session.Language(), prompts.NewError(prompts.StatusResumeIncomplete, prompts.Args{"Detail": detail}))
			if s.Sessions.RecordResumeFailure(session, message) {
				s.ResumeFailed(session.ID)
			}
			return
		}
		// A failed acknowledgement must not turn a restored guest into a
		// cold restore that would overwrite newer workspace files.
		log.Warn().Err(err).Uint("sandbox", id).Msg("Solo resume retry deferred")
	}
}

func resumePending(row *sandboxrecord.Resident, sessionID string) bool {
	return row.ThreadID == sessionID && row.Purpose == models.SandboxPurposeSolo && !row.CleanupPending &&
		row.RecoveryPhase == models.SandboxRecoveryPhaseUnset &&
		(row.RecoveryKind != models.SandboxRecoveryKindUnset || len(row.RecoveryPoints) != 0) &&
		(row.Status == models.SandboxStatusStopped || row.Status == models.SandboxStatusRunning || row.Status == models.SandboxStatusError)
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
		s.recordSoloRecoveryFailure(row, sandboxapi.ErrSoloSandboxGone)
		return
	}
	log.Warn().Uint("sandbox", row.ID).Str("name", row.Name).Msg("solo sandbox no longer exists at the provider; releasing it")
	s.Drop(ctx, row)
}

type resumeAttemptKey struct{}

// WithResumeAttempt binds retries and manual workers to the same durable
// session version. A later stop can reuse the same sandbox ID.
func WithResumeAttempt(ctx context.Context, row models.SoloSession) context.Context {
	row.Status = models.SoloStatusStarting
	return context.WithValue(ctx, resumeAttemptKey{}, &row)
}

func (s ResidentRecovery) checkAttempt(ctx context.Context, id uint) error {
	if err := sandboxops.CheckSoloActivity(ctx); err != nil {
		return err
	}
	if row, ok := ctx.Value(resumeAttemptKey{}).(*models.SoloSession); ok && (row.SandboxID != id || !s.Sessions.ResumePending(row)) {
		return sandboxapi.ErrRestoreClaimLost
	}
	return nil
}

func (s ResidentRecovery) restoreAttempt(ctx context.Context, id uint) (*sandbox.Sandbox, bool, error) {
	unlock, err := s.Lock(ctx, id)
	if err != nil {
		return nil, false, err
	}
	defer unlock()
	row, err := s.Get(id)
	if err != nil {
		return nil, false, err
	}
	if err := s.checkAttempt(ctx, id); err != nil {
		return nil, false, err
	}
	return s.EnsureLocked(ctx, row)
}

// ResumeSolo restores the common sandbox recovery point, then reconnects the
// Solo resident. Process memory survives only with a snapshot provider.
func (s ResidentRecovery) ResumeSolo(ctx context.Context, id uint) (bool, error) {
	sb, warm, err := s.restoreAttempt(ctx, id)
	if lost := s.checkAttempt(ctx, id); lost != nil {
		return false, lost
	}
	if err != nil {
		return false, err
	}
	row, err := s.Get(id)
	if err != nil {
		return false, fmt.Errorf("%w: %w", ErrSoloReconnectPending, err)
	}
	if row.Status != models.SandboxStatusRunning || row.CleanupPending {
		return false, errors.New("sandbox changed during resume")
	}
	// Attaching to a previous worker's already extracted workspace is
	// warm at the gateway, but the agent still needs conversation history.
	if row.RecoveryKind == models.SandboxRecoveryKindFiles {
		warm = false
	}
	if err := s.reconnectSolo(ctx, row, sb, true); err != nil {
		return false, fmt.Errorf("%w: %w", ErrSoloReconnectPending, err)
	}
	return warm, nil
}

// soloSessionStopped keeps background recovery from starting a sandbox the
// user stopped.
func (s ResidentRecovery) soloSessionStopped(row *sandboxrecord.Resident) bool {
	if row.ThreadID == "" {
		return false
	}
	status, err := s.Sessions.RecoverySessionStatus(row.ThreadID, row.ID)
	return err == nil && (status == models.SoloStatusStopped || status == models.SoloStatusStopping)
}
