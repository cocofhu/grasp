package service

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"sandbox-gateway/internal/cluster"
	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/store"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/link"
)

func (s *SandboxService) acquire(ctx context.Context, id string, wait bool) (*cluster.Guard, error) {
	if c := s.store.C; c != nil {
		if !wait {
			return c.TryLock(ctx, "lifecycle/"+id)
		}
		return c.Lock(ctx, "lifecycle/"+id)
	}
	mu := s.lifecycleMutex(id)
	if wait {
		mu.Lock()
	} else if !mu.TryLock() {
		return nil, nil
	}
	return &cluster.Guard{Context: ctx, Lifetime: context.Background(), Release: mu.Unlock}, nil
}

func (s *SandboxService) lifecycleMutex(id string) *sync.Mutex {
	lock, _ := s.lifecycleLocks.LoadOrStore(id, &sync.Mutex{})
	return lock.(*sync.Mutex)
}

// A non-zero-size token identifies one async attempt across the lock handoff.
// Superseded workers must neither run nor clear a newer attempt's marker.
type provisioningAttempt struct {
	reinstall bool
	// A tracked initial create is active before its first durable write
	// target exists. Stop reporting it as pending before readiness probes.
	dispatchingCreate atomic.Bool
	// Only interrupted Gateway creates can complete from a status probe.
	recovery *models.Sandbox
}

func (s *SandboxService) beginProvisioning(id string) *provisioningAttempt {
	attempt := new(provisioningAttempt)
	s.provisioning.Store(id, attempt)
	return attempt
}

func (s *SandboxService) ownsProvisioning(id string, attempt *provisioningAttempt) bool {
	current, ok := s.provisioning.Load(id)
	return ok && current == attempt
}

func (s *SandboxService) finishProvisioning(id string, attempt *provisioningAttempt) {
	s.provisioning.CompareAndDelete(id, attempt)
}

var errUnconfirmedReinstall = errors.New("replacement not confirmed, retry reinstall")

// The intent lives in the private specification, never in caller labels.
func pendingReinstall(sb *models.Sandbox) bool {
	if sb.SpecJSON == "" {
		return false
	}
	var intent savedSpec
	return json.Unmarshal([]byte(sb.SpecJSON), &intent) != nil || intent.Preparing != nil || intent.ReinstallID != "" ||
		(sb.Status == models.StatusDeleting && intent.Previous != nil)
}

func preparing(sb *models.Sandbox, id string) bool {
	var intent savedSpec
	return json.Unmarshal([]byte(sb.SpecJSON), &intent) == nil && intent.Preparing != nil && intent.Preparing.ID == id
}

// The provider may queue for longer than the request deadline. Keep the old
// binding until admission, and distinguish a rejected operation from a lost reply.
func (s *SandboxService) dispatchReplacement(ctx context.Context, sb *models.Sandbox, spec driver.Spec, keep bool) (bool, error) {
	sent := false
	commit := func(ctx context.Context) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !sent {
			if err := s.checkReplacementBatch(ctx, spec); err != nil {
				return err
			}
		}
		next := *sb
		if err := saveSpec(&next, spec); err != nil {
			return err
		}
		next.SetEnv(spec.Env)
		if err := s.store.Save(ctx, &next); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		s.retireRunner(sb)
		*sb = next
		sent = true
		return nil
	}
	if tracked, ok := s.drv.(driver.TrackedReinstaller); ok {
		err := tracked.ReinstallTracked(ctx, spec, keep, func(next driver.Spec) error {
			spec = next
			return commit(ctx)
		})
		return sent, err
	}
	if gate, ok := s.drv.(driver.ReinstallAdmitter); ok {
		err := gate.ReinstallWithAdmission(ctx, spec, keep, commit)
		return sent, err
	}
	if err := commit(ctx); err != nil {
		return false, err
	}
	return true, s.drv.Reinstall(ctx, spec, keep)
}

// A failed binding write may still have committed. Only the worker that
// knows it never dispatched the replacement may restore the prior binding.
// Compare the operation ID and use the observed version for the CAS.
func (s *SandboxService) cancelUnsent(ctx context.Context, original *models.Sandbox, id string) {
	current, err := s.store.Get(ctx, original.ID)
	if err != nil {
		s.deferReplacement(original.ID, err)
		return
	}
	if current.Status != models.StatusCreating {
		return
	}
	var intent savedSpec
	if json.Unmarshal([]byte(current.SpecJSON), &intent) != nil {
		return
	}
	if intent.Preparing != nil {
		if intent.Preparing.ID != id {
			return
		}
	} else if intent.ReinstallID != id {
		return
	}
	original.UpdatedAt = current.UpdatedAt
	s.abortPreparation(ctx, original, "provider request was not sent")
}

// No driver call is possible while the preparation marker is present.
// Restore the original workload state and expose the failed operation on GET.
func (s *SandboxService) abortPreparation(ctx context.Context, sb *models.Sandbox, reason string) {
	var intent savedSpec
	if err := json.Unmarshal([]byte(sb.SpecJSON), &intent); err != nil || intent.Preparing == nil {
		return
	}
	if err := saveSpec(sb, intent.Spec); err != nil {
		s.deferReplacement(sb.ID, err)
		return
	}
	sb.Status, sb.Error = intent.Preparing.PreviousStatus, "reinstall failed before replacement: "+reason
	if err := s.store.Save(ctx, sb); err != nil {
		s.deferReplacement(sb.ID, err)
	}
}

// Preparation retains the old intent unchanged. Only the next dispatch
// moves a possibly committed request into the new owner's inventory.
func rememberEarlierWrite(spec *driver.Spec) {
	if (spec.CreateID == "" && spec.ReinstallID == "") || (spec.Previous != nil && spec.Previous.Completed != nil) {
		return
	}
	if spec.Previous == nil {
		spec.Previous = &driver.ReplacementInventory{}
	}
	spec.Previous.Earlier = append(spec.Previous.Earlier, driver.InFlightWrite{
		Resource:         spec.PendingResource,
		ResourceIdentity: driver.ResourceIdentity{UID: spec.PendingUID, CreateID: spec.CreateID, ReinstallID: spec.ReinstallID},
	})
}

// A completed request cannot rule out an earlier POST committing after
// DELETE frees the name. Even a denied rollout can leave prerequisites.
func finishGeneration(spec *driver.Spec) {
	if spec.Previous != nil && len(spec.Previous.Earlier) != 0 {
		spec.Previous.Completed = &driver.ResourceIdentity{CreateID: spec.CreateID, ReinstallID: spec.ReinstallID}
	} else {
		spec.Previous = nil
	}
	spec.ReinstallID, spec.CreateID, spec.PendingResource, spec.PendingUID = "", "", "", ""
}

func (s *SandboxService) confirmReplacement(ctx context.Context, sb *models.Sandbox) error {
	// The last durable checkpoint includes any earlier write that the
	// driver accounted for during the handoff.
	spec, err := loadSpec(sb)
	if err != nil {
		return err
	}
	finishGeneration(&spec)
	if err := saveSpec(sb, spec); err != nil {
		return err
	}
	sb.Status = models.StatusCreating
	return s.store.Save(ctx, sb)
}

// RetryReinstallProbes retries the initial inventory until it succeeds.
// Local deletion intents are durable even when orphan collection is off.
func (s *SandboxService) RetryReinstallProbes(ctx context.Context) {
	if s.retryInventory.Swap(false) {
		s.ReconcileOnStartup(ctx)
		return
	}
	var cleanup sync.WaitGroup
	if s.store.C == nil {
		cleanup.Go(func() { s.retryDeletes(ctx) })
		defer cleanup.Wait()
	}
	s.retryProbes.Range(func(id, _ any) bool {
		if ctx.Err() != nil {
			return false
		}
		probe, cancel := context.WithTimeout(ctx, 20*time.Second)
		s.reconcileOne(probe, id.(string))
		cancel()
		return true
	})
}

func (s *SandboxService) deferProbe(id string) {
	if s.store.C == nil {
		s.retryProbes.LoadOrStore(id, "")
	}
}

func (s *SandboxService) deferReplacement(id string, err error) {
	s.deferProbe(id)
	log.Warn().Err(err).Str("sandbox_id", id).Msg("replacement confirmation deferred")
}

var ErrDeleteAwaitingCreate = errors.New("cleanup pending confirmation of a dispatched create")

var ErrRestoreInputs = errors.New("use POST /start with a fresh runtime bootstrap batch for cold restore")

var ErrRestorePending = errors.New("cold restore prerequisite is still pending, retry /start after confirmation")

var errUnconfirmedCreate = errors.New("initial creation not confirmed")

func pendingCreate(sb *models.Sandbox) bool {
	var intent savedSpec
	return json.Unmarshal([]byte(sb.SpecJSON), &intent) == nil && intent.CreateID != ""
}

func awaitingCreate(sb *models.Sandbox) bool {
	return (sb.Status == models.StatusCreating || sb.Status == models.StatusError) && pendingCreate(sb) && !pendingReinstall(sb)
}

// Poll lets Server's readiness loop confirm a late commit before the next
// background sweep. A busy lifecycle owner always retains its turn.
func (s *SandboxService) Poll(ctx context.Context, id string) (*models.Sandbox, error) {
	sb, err := s.store.Get(ctx, id)
	if err != nil || !awaitingCreate(sb) {
		return sb, err
	}
	guard, err := s.acquire(ctx, id, false)
	if err != nil || guard == nil {
		return sb, err
	}
	defer guard.Release()
	current, err := s.store.Get(guard.Context, id)
	if err != nil || !awaitingCreate(current) {
		return current, err
	}
	// A slow provider must not spend the database readback budget. Both
	// operations still stop if the caller cancels or the guard is lost.
	probe, cancel := context.WithTimeout(guard.Context, 2*time.Second)
	s.recoverCreate(probe, current)
	cancel()
	read, stop := context.WithTimeout(guard.Context, 2*time.Second)
	defer stop()
	return s.store.Get(read, id)
}

// A dispatched request may have committed. Keep its ID and the pollable
// state through the confirmation window. Definite rejections can be retried.
func (s *SandboxService) allocationFailed(ctx context.Context, sb *models.Sandbox, spec driver.Spec, err error) {
	if errors.Is(err, errCreateCheckpoint) {
		s.failCreateCheckpoint(ctx, sb, spec.CreateID)
		return
	}
	if spec.CreateID == "" {
		s.fail(ctx, sb.ID, err.Error())
		return
	}
	if errors.Is(err, driver.ErrCreateUncertain) {
		// The durable checkpoint already identifies the dispatched request.
		sb.Status, sb.Error = models.StatusCreating, ""
		s.deferProbe(sb.ID)
		log.Warn().Err(err).Str("sandbox_id", sb.ID).Msg("allocation awaiting confirmation")
	} else {
		finishGeneration(&spec)
		if saveSpec(sb, spec) != nil {
			s.deferProbe(sb.ID)
			return
		}
		sb.Status, sb.Error = models.StatusError, err.Error()
	}
	if !s.persist(ctx, sb, "persist allocation result") {
		s.deferProbe(sb.ID)
	}
}

// Only cold restore can retry from an archive after an unconfirmed write
// ages out. Initial creation must keep checking the original operation.
func (s *SandboxService) checkPrerequisite(ctx context.Context, sb *models.Sandbox, spec driver.Spec) error {
	observer, ok := s.drv.(driver.CreateObserver)
	if !ok {
		return errUnconfirmedCreate
	}
	found, err := observer.CreateCommitted(ctx, spec)
	if err != nil || found {
		return err
	}
	if !sb.WorkloadReleased {
		return errUnconfirmedCreate
	}
	if sb.Status != models.StatusError && time.Since(sb.UpdatedAt) < s.cfg.FinalizeTimeout {
		return ErrRestorePending
	}
	return nil
}

func (s *SandboxService) deferUnconfirmedCreate(ctx context.Context, sb *models.Sandbox) {
	s.deferProbe(sb.ID)
	if sb.Status != models.StatusError && time.Since(sb.UpdatedAt) >= s.cfg.FinalizeTimeout {
		sb.Status, sb.Error = models.StatusError, errUnconfirmedCreate.Error()
		s.persist(ctx, sb, "persist interrupted creation")
	}
}

// A prerequisite checkpoint excludes a subsequent Deployment request.
// Keep the operation and target on the failed row for conditional cleanup.
func (s *SandboxService) recoverPrerequisite(ctx context.Context, sb *models.Sandbox, spec driver.Spec) {
	reason := "initial creation interrupted before workload dispatch"
	if sb.WorkloadReleased {
		reason = "cold restore interrupted before workload creation, retry /start"
	}
	if sb.Status == models.StatusError && (sb.WorkloadReleased || sb.Error == reason) {
		return
	}
	if err := s.checkPrerequisite(ctx, sb, spec); err != nil {
		if errors.Is(err, errUnconfirmedCreate) {
			s.deferUnconfirmedCreate(ctx, sb)
		} else {
			s.deferProbe(sb.ID)
		}
		return
	}
	sb.Status, sb.Error = models.StatusError, reason
	if !s.persist(ctx, sb, "record interrupted allocation") {
		s.deferProbe(sb.ID)
	}
}

// Caller holds the lifecycle guard. Keep the intent on a miss, including
// after reporting an interrupted create, so a later commit can be adopted.
func (s *SandboxService) recoverCreate(ctx context.Context, sb *models.Sandbox) bool {
	observer, ok := s.drv.(driver.CreateObserver)
	spec, err := s.specForStart(sb)
	if !ok || err != nil || s.verifyTarget(ctx) != nil {
		s.deferProbe(sb.ID)
		return false
	}
	if spec.PendingResource != "" {
		s.recoverPrerequisite(ctx, sb, spec)
		return false
	}
	h, err := observer.ObserveCreate(ctx, spec)
	if err != nil {
		s.deferProbe(sb.ID)
		log.Warn().Err(err).Str("sandbox_id", sb.ID).Msg("initial creation probe deferred")
		return false
	}
	if h == nil || h.ID != sb.ID || h.Namespace != sb.Namespace || h.Status != driver.StatusRunning {
		s.deferUnconfirmedCreate(ctx, sb)
		return false
	}
	finishGeneration(&spec)
	sb.Name, sb.Status, sb.Error, sb.WorkloadReleased = h.Name, models.StatusRunning, "", false
	if saveSpec(sb, spec) != nil || !s.persist(ctx, sb, "confirm initial creation") {
		s.deferProbe(sb.ID)
		return false
	}
	return true
}

func (s *SandboxService) recoverReplacement(ctx context.Context, sb *models.Sandbox) bool {
	var intent savedSpec
	if json.Unmarshal([]byte(sb.SpecJSON), &intent) == nil && intent.Preparing != nil {
		s.abortPreparation(ctx, sb, "preparation interrupted")
		return false
	}
	observer, ok := s.drv.(driver.ReinstallObserver)
	spec, err := loadSpec(sb)
	if ok && err == nil && spec.ReinstallID != "" {
		if spec.Previous != nil && spec.Previous.Completed != nil {
			// Rejected writes cannot produce a delayed replacement.
			return false
		}
		generation, err := observer.ReinstallID(ctx, sb.ID)
		if err == nil && generation != spec.ReinstallID {
			// Keep the explicit retry path available while waiting for a late
			// provider commit. Repeated misses must not rewrite the same row.
			s.deferProbe(sb.ID)
			if sb.Status == models.StatusError {
				return false
			}
		}
		if err == nil && generation == spec.ReinstallID {
			err = s.confirmReplacement(ctx, sb)
			if err == nil {
				return true
			}
		}
		if err != nil {
			// The age of the old owner's request is not evidence of a mismatch.
			// Keep the persisted intent intact for a later read-only probe.
			s.deferReplacement(sb.ID, err)
			return false
		}
	}
	// Keep the old workload and the intent for an explicit retry. Replaying
	// an interrupted destructive reinstall could erase a retained workspace.
	sb.Status, sb.Error = models.StatusError, errUnconfirmedReinstall.Error()
	s.persist(ctx, sb, "reconcile interrupted reinstall")
	return false
}

func applyColdRestoreOptions(spec *driver.Spec, opts driver.StartOptions) error {
	if workspace, exists := opts.RestoreEnv["WORKSPACE_DIR"]; exists && workspace != spec.WorkspaceDir {
		return fmt.Errorf("cold restore cannot change the workspace directory")
	}
	if opts.RestoreEnv != nil || len(opts.ReplaceEnvKeys) > 0 {
		spec.Env = mergeEnv(spec.Env, nil)
		for _, key := range opts.ReplaceEnvKeys {
			delete(spec.Env, key)
		}
		for key, value := range opts.RestoreEnv {
			spec.Env[key] = value
		}
	}
	return nil
}

// A delayed request must still target the launch observed before Server
// prepared the restore inputs. Check it under the lifecycle guard.
func (s *SandboxService) checkedStartSpec(ctx context.Context, sb *models.Sandbox, observed string) (driver.Spec, error) {
	spec, err := s.specForStart(sb)
	if err != nil {
		return driver.Spec{}, err
	}
	if err := s.verifyTarget(ctx); err != nil {
		return driver.Spec{}, err
	}
	if spec.ReinstallID != "" {
		return driver.Spec{}, errUnconfirmedReinstall
	}
	projectRestore := sb.WorkloadReleased && spec.Env["GRASP_PROJECT_RUNTIME"] == "1"
	if (observed != "" || projectRestore) && observed != binding(spec.Env) {
		return driver.Spec{}, errors.New("stale restore launch")
	}
	return spec, nil
}

// StartPrepared resumes a snapshot or recreates a released workload from the
// persisted specification. Grasp restores files before admitting new work.
func (s *SandboxService) StartPrepared(ctx context.Context, id string, opts driver.StartOptions) error {
	guard, err := s.acquire(ctx, id, true)
	if err != nil {
		return err
	}
	ctx = guard.Context
	handed := false
	defer func() {
		if !handed {
			guard.Release()
		}
	}()
	sb, err := s.store.Get(ctx, id)
	if err != nil {
		return err
	}
	if sb.Status == models.StatusDeleting || sb.Status == models.StatusStopping {
		return fmt.Errorf("sandbox cleanup is in progress")
	}
	if sb.Status == models.StatusCreating && !sb.WorkloadReleased {
		return s.retrySnapshot(ctx, sb)
	}
	if sb.Status == models.StatusPulling {
		return nil
	}
	spec, err := s.checkedStartSpec(ctx, sb, opts.RuntimeBinding)
	if err != nil {
		return err
	}
	if sb.Status == models.StatusCreating && spec.PendingResource == "" {
		return nil
	}
	if sb.WorkloadReleased {
		err := s.startCold(guard, sb, spec, opts, false)
		// A ready original never handed off the guard. Only acknowledge
		// adoption once a fresh probe and the database update both succeed.
		if errors.Is(err, driver.ErrColdReady) && s.recoverCreate(ctx, sb) {
			return nil
		}
		handed = err == nil
		return err
	}
	if spec.CreateID != "" {
		return errUnconfirmedCreate
	}
	// A retained process can temporarily lose readiness without restarting.
	// Keep its launch intact until the driver confirms that it has stopped.
	state, err := s.retainedInFlight(ctx, sb, spec)
	if err != nil {
		return err
	}
	if state == driver.StatusRunning && sb.Status == models.StatusRunning {
		return nil
	}
	observeOnly := state == driver.StatusPending || state == driver.StatusRunning
	start := s.drv.Start
	switch {
	case state == driver.StatusPending && sb.Status == models.StatusRunning:
		err = saveLaunch(sb, savedSpec{Spec: spec, ReadinessBinding: binding(spec.Env)})
	case !observeOnly:
		start, err = s.prepareStart(ctx, sb, spec, opts)
	}
	if err != nil {
		return err
	}
	// Publish the ticket and runnable phase together before the provider
	// starts the process. Other replicas must serve it even if Start hangs.
	sb.Status, sb.Error = models.StatusCreating, ""
	attempt := s.beginProvisioning(id)
	if err := s.store.Save(ctx, sb); err != nil {
		s.finishProvisioning(id, attempt)
		return err
	}
	if !observeOnly {
		started := time.Now()
		startErr := start(ctx, id)
		recordProvider(ctx, "start", started, startErr)
		if err := startErr; err != nil {
			s.reconcileRetained(guard.Lifetime, attempt, sb)
			return err
		}
	}
	handed = true
	s.handoff(guard, id, attempt, func(life context.Context) {
		s.finalizeRetained(life, id)
	})
	return nil
}

func (s *SandboxService) finalizeRetained(life context.Context, id string) {
	current, err := s.store.Get(life, id)
	if err != nil {
		s.deferProbe(id)
		return
	}
	if current.Status != models.StatusCreating {
		return
	}
	if expected := readinessBinding(current); expected != "" {
		s.waitForReadiness(life, current, expected)
		return
	}
	s.finalize(life, id)
}

// This wait is bounded like provisioning, but its deadline only ends the
// observation. Status and reconciliation can check the same launch later.
func (s *SandboxService) waitForReadiness(life context.Context, sb *models.Sandbox, expected string) {
	ctx, cancel := context.WithTimeout(life, s.cfg.FinalizeTimeout)
	defer cancel()
	for {
		st, err := s.checkReadiness(ctx, sb, expected)
		if err == nil && st != driver.StatusPending {
			return
		}
		select {
		case <-ctx.Done():
			s.deferProbe(sb.ID)
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func readinessBinding(sb *models.Sandbox) string {
	if sb.Status != models.StatusCreating || sb.WorkloadReleased || sb.Error != "" {
		return ""
	}
	var intent savedSpec
	if json.Unmarshal([]byte(sb.SpecJSON), &intent) != nil || intent.Preparing != nil ||
		intent.CreateID != "" || intent.ReinstallID != "" {
		return ""
	}
	return intent.ReadinessBinding
}

// The lifecycle guard serializes observations. The versioned save clears
// the private marker only if this exact launch still owns the row.
func (s *SandboxService) checkReadiness(ctx context.Context, sb *models.Sandbox, expected string) (driver.Status, error) {
	spec, err := s.specForStart(sb)
	if err != nil {
		return "", err
	}
	if binding(spec.Env) != expected {
		return "", errInvalidSpec
	}
	if err := s.verifyTarget(ctx); err != nil {
		return "", err
	}
	st, err := s.drv.Status(ctx, sb.ID)
	if err != nil || st == driver.StatusPending {
		return st, err
	}
	next := *sb
	switch st {
	case driver.StatusRunning:
		next.Status = models.StatusRunning
	case driver.StatusStopped:
		next.Status, next.Error = models.StatusError, "runtime workload stopped"
	case driver.StatusNotFound:
		next.Status, next.Error = models.StatusError, "resource not found"
	default:
		next.Status, next.Error = models.StatusError, "runtime workload failed"
	}
	if err := saveSpec(&next, spec); err != nil {
		return "", err
	}
	return st, s.store.Save(ctx, &next)
}

// Snapshot drivers resume the same process. Drivers that refresh startup
// inputs must first distinguish a new boot from an existing workload.
func (s *SandboxService) retainedInFlight(ctx context.Context, sb *models.Sandbox, spec driver.Spec) (driver.Status, error) {
	_, prepares := s.drv.(driver.StartPreparer)
	if spec.Bootstrap == "" || (!prepares && sb.Status != models.StatusRunning) {
		return "", nil
	}
	state, err := s.drv.Status(ctx, sb.ID)
	if err != nil {
		return "", err
	}
	if !prepares && state != driver.StatusRunning {
		return "", nil
	}
	switch state {
	case driver.StatusRunning, driver.StatusPending, driver.StatusStopped:
		return state, nil
	default:
		return "", fmt.Errorf("cannot confirm retained workload state: %s", state)
	}
}

// A lost provider reply is not proof that Start failed. Use the same
// guarded observation as crash recovery, without issuing a second Start.
func (s *SandboxService) reconcileRetained(life context.Context, attempt *provisioningAttempt, sb *models.Sandbox) {
	defer s.finishProvisioning(sb.ID, attempt)
	ctx, cancel := context.WithTimeout(life, 2*time.Second)
	defer cancel()
	status, err := s.drv.Status(ctx, sb.ID)
	if err != nil {
		s.deferProbe(sb.ID)
		return
	}
	if status != driver.StatusRunning && status != driver.StatusStopped {
		s.deferProbe(sb.ID)
		return
	}
	if err := s.store.FinishRuntimeRecovery(ctx, sb, string(status), ""); err != nil {
		s.deferProbe(sb.ID)
	}
}

// A failed credential write can leave the new VM and its durable restore
// intent present. Resume just that operation with the already committed key.
// The lifecycle guard rules out a concurrent initial start.
func (s *SandboxService) retrySnapshot(ctx context.Context, sb *models.Sandbox) error {
	snapshots, ok := s.drv.(driver.SnapshotRestorer)
	if !ok || pendingReinstall(sb) {
		return nil
	}
	if err := s.verifyTarget(ctx); err != nil {
		return err
	}
	replace, err := snapshots.SnapshotReplacement(ctx, sb.ID)
	if err != nil {
		return err
	}
	spec, err := s.specForStart(sb)
	if err != nil {
		return err
	}
	if replace {
		if err := snapshots.StartSnapshot(ctx, spec); err != nil {
			return err
		}
	} else {
		native, ok := s.drv.(driver.NativeResumeRetrier)
		if !ok || spec.CreateID != "" {
			return nil
		}
		if retried, err := native.RetryNativeResume(ctx, spec); err != nil || !retried {
			return err
		}
	}
	if !s.drv.VerifyRunner(ctx, spec) {
		return ErrRestorePending
	}
	return s.store.FinishRuntimeRecovery(ctx, sb, models.StatusRunning, "")
}

// A native pause resumes the same process. A memory checkpoint restored
// into a different VM carries the old environment and needs a fresh identity
// before it can connect. Commit it before dispatch just like a file restore.
func (s *SandboxService) prepareStart(ctx context.Context, sb *models.Sandbox, spec driver.Spec, opts driver.StartOptions) (func(context.Context, string) error, error) {
	if snapshots, ok := s.drv.(driver.SnapshotRestorer); ok {
		replace, err := snapshots.SnapshotReplacement(ctx, sb.ID)
		if err != nil {
			return nil, err
		}
		if replace {
			if err := s.prepareSnapshot(sb, &spec); err != nil {
				return nil, err
			}
			return func(ctx context.Context, _ string) error {
				return snapshots.StartSnapshot(ctx, spec)
			}, nil
		}
	}
	return s.drv.Start, s.prepareRetained(ctx, sb, spec, opts)
}

func (s *SandboxService) prepareSnapshot(sb *models.Sandbox, spec *driver.Spec) error {
	var grant bootGrant
	if spec.Bootstrap != "" {
		var err error
		grant, err = s.cfg.Pool.unsealBoot(*spec)
		if err != nil {
			return err
		}
	}
	requireWorkspaceRestore(spec)
	// A restored process keeps its original registration URL and trust roots.
	s.cfg.Pool.rotateIdentity(sb.ID, spec.Env)
	delete(spec.Env, "GRASP_RUNTIME_URL")
	delete(spec.Env, "SANDBOX_INJECT_HEADERS")
	if spec.Bootstrap != "" {
		grant.Generation = spec.Env[link.GenerationEnv]
		if err := s.cfg.Pool.sealBoot(spec, grant); err != nil {
			return err
		}
	}
	sb.SetEnv(spec.Env)
	return saveSpec(sb, *spec)
}

// Keep retained workspaces in place. Snapshot drivers resume a live process
// and only need to retire the old ticket. Other drivers boot a new process.
func (s *SandboxService) prepareRetained(ctx context.Context, sb *models.Sandbox, spec driver.Spec, opts driver.StartOptions) error {
	if opts.Bootstrap == nil && opts.BootstrapScript == "" && spec.Bootstrap == "" {
		return nil
	}
	if p, ok := s.drv.(driver.StartPreparer); ok {
		if spec.Bootstrap == "" || opts.Bootstrap == nil {
			return ErrRestoreInputs
		}
		if err := s.issueBoot(&spec, opts.Bootstrap, false); err != nil {
			return err
		}
		repair := driver.StartOptions{RunnerGeneration: spec.Env[link.GenerationEnv], BootstrapScript: opts.BootstrapScript, RuntimeURL: spec.Env["GRASP_RUNTIME_URL"], RuntimeHeaders: spec.Env["SANDBOX_INJECT_HEADERS"]}
		if err := p.PrepareStart(ctx, sb.ID, repair); err != nil {
			return err
		}
	} else {
		if spec.Bootstrap == "" {
			return nil
		}
		previous, err := s.cfg.Pool.unsealBoot(spec)
		if err != nil {
			return err
		}
		delete(spec.Env, "GRASP_RUNTIME_URL")
		delete(spec.Env, "SANDBOX_INJECT_HEADERS")
		if err := s.cfg.Pool.sealBoot(&spec, previous); err != nil {
			return err
		}
	}
	sb.SetEnv(spec.Env)
	return saveSpec(sb, spec)
}

// startCold is also the preserve-data repair path for a failed cold rollout.
// A released record is the durable proof of the preceding archive stop.
func (s *SandboxService) startCold(guard *cluster.Guard, sb *models.Sandbox, spec driver.Spec, opts driver.StartOptions, requireExisting bool) error {
	var repair *driver.ColdRepair
	repairer, canRepair := s.drv.(driver.ColdRepairer)
	if spec.CreateID != "" {
		if !canRepair {
			return errUnconfirmedCreate
		}
		if spec.PendingResource != "" {
			if err := s.checkPrerequisite(guard.Context, sb, spec); err != nil {
				return err
			}
		} else if sb.Status != models.StatusError {
			return errUnconfirmedCreate
		}
	}
	// Only Server can publish fresh grants. A definitive rejection clears
	// the operation ID, but the saved URLs can still have expired.
	if spec.Bootstrap != "" && opts.Bootstrap == nil {
		return ErrRestoreInputs
	}
	if spec.CreateID != "" {
		var err error
		repair, err = repairer.PrepareColdRepair(guard.Context, spec)
		if err != nil {
			return err
		}
	}
	if requireExisting && repair == nil {
		return errUnconfirmedCreate
	}
	requireWorkspaceRestore(&spec)
	if err := applyColdRestoreOptions(&spec, opts); err != nil {
		return err
	}
	if spec.RestoreRevision != "" && spec.Env["GRASP_PROJECT_RUNTIME"] != "1" {
		return ErrRestoreInputs
	}
	if err := s.cfg.Pool.attach(sb.ID, spec.Env, spec.Labels); err != nil {
		return err
	}
	if err := s.issueBoot(&spec, opts.Bootstrap, true); err != nil {
		return err
	}
	if spec.CreateID == "" {
		sb.SetEnv(spec.Env)
		if err := saveSpec(sb, spec); err != nil {
			return err
		}
	}
	// Keep the old binding during the handoff even after a 404. A delayed
	// Deployment might become ready before the worker takes over.
	sb.Status, sb.Error = models.StatusCreating, ""
	attempt := s.beginProvisioning(sb.ID)
	if err := s.store.Save(guard.Context, sb); err != nil {
		s.finishProvisioning(sb.ID, attempt)
		return err
	}
	s.handoff(guard, sb.ID, attempt, func(life context.Context) { s.recreate(life, sb.ID, repair, spec) })
	return nil
}

// The first read can miss a late Deployment. In either case, checkpoint
// the exact observation under the original binding before erasing evidence.
func (s *SandboxService) prepareRecreation(ctx context.Context, sb *models.Sandbox, spec *driver.Spec, repair *driver.ColdRepair) error {
	if err := s.verifyTarget(ctx); err != nil {
		return err
	}
	// A rejected restore can leave a retained workspace and earlier
	// requests. Only a clean file stop permits removing all prerequisites.
	if spec.CreateID == "" && (spec.Previous == nil || spec.Previous.Completed == nil) {
		return s.removeFileWorkload(ctx, sb, spec)
	}
	if repair == nil {
		repairer, ok := s.drv.(driver.ColdRepairer)
		if !ok {
			return errUnconfirmedCreate
		}
		var err error
		repair, err = repairer.PrepareColdRepair(ctx, *spec)
		if err != nil || repair == nil {
			return err
		}
	}
	spec.Previous = repair.Inventory
	if err := saveSpec(sb, *spec); err != nil {
		return err
	}
	if err := s.store.Save(ctx, sb); err != nil {
		return err
	}
	return repair.Remove(ctx)
}

func (s *SandboxService) recreate(life context.Context, id string, repair *driver.ColdRepair, next driver.Spec) {
	ctx, cancel := context.WithTimeout(life, s.cfg.FinalizeTimeout)
	defer cancel()
	sb, err := s.store.Get(ctx, id)
	if err != nil {
		s.deferProbe(id)
		return
	}
	if sb.Status != models.StatusCreating {
		return
	}
	spec, err := s.specForStart(sb)
	if err == nil && spec.CreateID != next.CreateID {
		// A prepared removal belongs to the operation read at admission.
		return
	}
	if err == nil {
		err = s.prepareRecreation(ctx, sb, &spec, repair)
		if errors.Is(err, driver.ErrColdReady) {
			s.recoverCreate(ctx, sb)
			return
		}
		if err == nil && spec.CreateID != "" {
			// Carry forward the checkpoint, not the pre-handoff history.
			rememberEarlierWrite(&spec)
		}
	}
	if err == nil {
		err = s.ensureImageBeforeCreate(ctx, sb, spec.Image)
	}
	if repairer, ok := s.drv.(driver.ColdRepairer); ok && err == nil && (spec.Previous != nil || spec.CreateID != "") {
		// Verify the retained Secret against its original binding before
		// switching to the credentials for the next conditional update.
		spec.Previous, err = repairer.RestoreInventory(ctx, spec)
	}
	if err != nil {
		s.fail(life, id, fmt.Sprintf("restore workload: %v", err))
		return
	}
	if spec.CreateID != "" {
		spec.Env, spec.Config, spec.Bootstrap = next.Env, next.Config, next.Bootstrap
		spec.RestoreRevision = next.RestoreRevision
		sb.SetEnv(spec.Env)
	}
	h, err := s.dispatchCreate(ctx, sb, &spec)
	if err != nil {
		s.allocationFailed(life, sb, spec, fmt.Errorf("restore workload: %w", err))
		return
	}
	if spec.CreateID != "" {
		s.recoverCreate(ctx, sb)
		return
	}
	sb.Name, sb.Namespace, sb.WorkloadReleased = h.Name, h.Namespace, false
	if err = s.store.Save(ctx, sb); err != nil {
		s.fail(life, id, fmt.Sprintf("restore workload: %v", err))
		return
	}
	s.finalize(life, id)
}

var errCreateCheckpoint = errors.New("could not record creation step")

// Save the binding, operation ID and actual write target together. Publishing
// a bare operation ID first would make a crash look like a Deployment POST.
func (s *SandboxService) dispatchCreate(ctx context.Context, sb *models.Sandbox, spec *driver.Spec) (*driver.Handle, error) {
	started := time.Now()
	h, err := s.createWithCheckpoint(ctx, sb, spec)
	recordProvider(ctx, "create", started, err)
	return h, err
}

func (s *SandboxService) createWithCheckpoint(ctx context.Context, sb *models.Sandbox, spec *driver.Spec) (*driver.Handle, error) {
	tracked, ok := s.drv.(driver.TrackedCreator)
	if !ok {
		return s.drv.Create(ctx, *spec)
	}
	spec.CreateID, spec.PendingResource, spec.PendingUID = uuid.NewString(), "", ""
	checkpoint := func(resource, uid string) error {
		spec.PendingResource, spec.PendingUID = resource, uid
		next := *sb
		if err := saveSpec(&next, *spec); err != nil {
			return errors.Join(errCreateCheckpoint, err)
		}
		if err := s.store.Save(ctx, &next); err != nil {
			return errors.Join(errCreateCheckpoint, err)
		}
		*sb = next
		return nil
	}
	return tracked.CreateTracked(ctx, *spec, checkpoint)
}

// A failed checkpoint may have committed. The worker knows it did not
// issue that write. Only settle its own generation, retaining older requests.
func (s *SandboxService) failCreateCheckpoint(ctx context.Context, expected *models.Sandbox, generation string) {
	id := expected.ID
	sb, err := s.store.Get(ctx, id)
	if err != nil {
		s.deferProbe(id)
		return
	}
	if sb.Status != models.StatusCreating || sb.WorkloadReleased != expected.WorkloadReleased {
		return
	}
	spec, err := loadSpec(sb)
	if err != nil {
		s.deferProbe(id)
		return
	}
	// A rejected first checkpoint leaves the prior generation unchanged.
	// A later attempt, however, must not be marked as failed by this worker.
	if spec.CreateID != generation && !sb.UpdatedAt.Equal(expected.UpdatedAt) {
		return
	}
	if spec.CreateID == generation {
		finishGeneration(&spec)
		if err := saveSpec(sb, spec); err != nil {
			s.deferProbe(id)
			return
		}
	}
	sb.Status, sb.Error = models.StatusError, errCreateCheckpoint.Error()
	if sb.WorkloadReleased {
		sb.Error = "could not record cold restore step"
	}
	if !s.persist(ctx, sb, "record unsent creation step") {
		s.deferProbe(id)
	}
}

// Stop releases runtime resources after the caller has committed its file
// archive, or waits for an E2B snapshot to become durable before reporting success.
func (s *SandboxService) Stop(ctx context.Context, id string, keep int) error {
	return s.stop(ctx, id, keep, "")
}

type fileStop struct {
	ticket  string
	updated time.Time
	status  string
}

func (f fileStop) value() string {
	return fmt.Sprintf("%d/%s/%s", f.updated.UnixNano(), f.status, f.ticket)
}

// PrepareFileStop invalidates any earlier confirmation before the caller
// inspects or unlocks a retained workspace. Bind the offer to the persisted workload version.
func (s *SandboxService) PrepareFileStop(ctx context.Context, id string) (string, bool, error) {
	guard, err := s.acquire(ctx, id, true)
	if err != nil {
		return "", false, err
	}
	defer guard.Release()
	ctx = guard.Context
	if _, snapshot := s.drv.(driver.SnapshotPauser); snapshot {
		return "", false, errors.New("snapshot driver cannot release a file archive")
	}
	sb, err := s.store.Get(ctx, id)
	if err != nil {
		return "", false, err
	}
	running := sb.Status == models.StatusRunning && !sb.WorkloadReleased
	if !running && sb.Status != models.StatusStopping && !(sb.Status == models.StatusStopped && sb.WorkloadReleased) {
		return "", false, errors.New("cannot confirm original file workload")
	}
	offer := fileStop{ticket: rand.Text(), updated: sb.UpdatedAt, status: sb.Status}
	if c := s.store.C; c != nil {
		name := "stop/" + id
		_, rev, err := c.Read(ctx, name)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", false, err
		}
		if _, err = c.Write(ctx, name, rev, offer.value()); err != nil {
			return "", false, err
		}
	} else {
		s.fileStops.Store(id, offer)
	}
	return offer.ticket, running, nil
}

// ConfirmFileStop consumes a single preparation under the same lifecycle
// lock as the destructive operation. Only the server that sealed and checked
// the workspace may confirm its offer.
func (s *SandboxService) ConfirmFileStop(ctx context.Context, id string, keep int, ticket string) error {
	if ticket == "" {
		return errors.New("missing file release ticket")
	}
	return s.stop(ctx, id, keep, ticket)
}

func (s *SandboxService) stop(ctx context.Context, id string, keep int, ticket string) error {
	if keep < 1 {
		return fmt.Errorf("backupKeep must be positive")
	}
	guard, err := s.acquire(ctx, id, true)
	if err != nil {
		return err
	}
	defer guard.Release()
	ctx = guard.Context
	sb, err := s.store.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := s.checkNamespace(sb); err != nil {
		return err
	}
	if err := s.verifyTarget(ctx); err != nil {
		return err
	}
	if ticket != "" {
		offer := fileStop{ticket: ticket, updated: sb.UpdatedAt, status: sb.Status}
		if c := s.store.C; c != nil {
			name := "stop/" + id
			v, rev, err := c.Read(ctx, name)
			if err != nil || v != offer.value() || c.Delete(ctx, name, rev) != nil {
				return errors.New("file release preparation changed")
			}
		} else if !s.fileStops.CompareAndDelete(id, offer) {
			return errors.New("file release preparation changed")
		}
	} else if err := s.clearFileStop(ctx, id); err != nil {
		return err
	}
	if sb.Status == models.StatusDeleting {
		return fmt.Errorf("sandbox deletion is in progress")
	}
	if sb.Status == models.StatusStopped && sb.WorkloadReleased {
		return nil
	}
	spec, err := loadSpec(sb)
	if err != nil {
		return err
	} else if spec.CreateID != "" {
		return errUnconfirmedCreate
	} else if spec.ReinstallID != "" {
		return errUnconfirmedReinstall
	}
	sb.Status = models.StatusStopping
	if err := s.store.Save(ctx, sb); err != nil {
		return err
	}
	s.retireRunner(sb)
	if pauser, ok := s.drv.(driver.SnapshotPauser); ok {
		err = pauser.PauseSnapshot(ctx, id, keep)
	} else {
		err = s.removeFileWorkload(ctx, sb, &spec)
	}
	if err != nil {
		// Get and List expose this field. Keep the public pending message
		// consistent with Stop even when a provider adds diagnostic context.
		if errors.Is(err, driver.ErrPausePending) {
			sb.Error = driver.ErrPausePending.Error()
		} else {
			sb.Error = err.Error()
		}
		if saveErr := s.store.Save(guard.Lifetime, sb); saveErr != nil {
			return errors.Join(err, saveErr)
		}
		return err
	}
	sb.Status, sb.Error = models.StatusStopped, ""
	_, snapshot := s.drv.(driver.SnapshotPauser)
	sb.WorkloadReleased = !snapshot
	if sb.WorkloadReleased && spec.Previous != nil {
		s.deferProbe(id)
	}
	return s.store.Save(guard.Lifetime, sb)
}

// The caller owns the lifecycle guard and saves the resulting transition.
// A file stop removes the current generation but keeps the archive and
// any earlier requests that can still acquire a resource name.
func (s *SandboxService) removeFileWorkload(ctx context.Context, sb *models.Sandbox, spec *driver.Spec) error {
	if spec.Previous == nil {
		return s.drv.Destroy(ctx, sb.ID)
	}
	cleaner, ok := s.drv.(driver.PendingCleaner)
	if !ok {
		return errUnconfirmedReinstall
	}
	_, err := cleaner.DestroyPendingTracked(ctx, *spec, func(progress driver.Spec) error {
		if err := saveSpec(sb, progress); err != nil {
			return err
		}
		if err := s.store.Save(ctx, sb); err != nil {
			return err
		}
		*spec = progress
		return nil
	})
	if err != nil {
		return err
	}
	// The inventory of the removed workload no longer authorizes deletion.
	// Only previously dispatched writes can be observed after this stop.
	earlier := spec.Previous.EarlierCreates()
	spec.Previous, spec.DeleteConfirmed = nil, false
	if len(earlier) != 0 {
		spec.Previous = &driver.ReplacementInventory{Earlier: earlier}
	}
	return saveSpec(sb, *spec)
}

// Re-read under the same guard as /start. A restore that already took
// ownership of the record must never be cleaned as an archived workload.
func (s *SandboxService) reconcileArchive(ctx context.Context, sb *models.Sandbox) {
	spec, err := loadSpec(sb)
	if err != nil || spec.Previous == nil || spec.CreateID != "" || pendingReinstall(sb) {
		return
	}
	original := sb.SpecJSON
	retained := spec.Previous.Completed != nil
	err = s.prepareRecreation(ctx, sb, &spec, nil)
	// Cold repair checkpoints its inventory before removal. A file stop
	// also drops the inventory of the removed workload after success.
	if err == nil && !retained && sb.SpecJSON != original {
		err = s.store.Save(ctx, sb)
	}
	if err != nil {
		log.Warn().Err(err).Str("sandbox_id", sb.ID).Msg("archived workload cleanup deferred")
	}
	if err != nil || (spec.Previous != nil && len(spec.Previous.Earlier) > 0) {
		s.deferProbe(sb.ID)
	}
}

func (s *SandboxService) clearFileStop(ctx context.Context, id string) error {
	if c := s.store.C; c != nil {
		name := "stop/" + id
		_, rev, err := c.Read(ctx, name)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return c.Delete(ctx, name, rev)
	}
	s.fileStops.Delete(id)
	return nil
}

// Destroy retains an explicit cleanup intent until the driver confirms success.
// A retry therefore cannot lose the only identifier needed to reclaim resources.
func (s *SandboxService) Destroy(ctx context.Context, idOrName string) error {
	sb, err := s.lookup(ctx, idOrName)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.destroy(ctx, sb.ID, false)
}

func (s *SandboxService) destroy(ctx context.Context, id string, retry bool) error {
	guard, err := s.acquire(ctx, id, !retry)
	if err != nil || guard == nil {
		return err
	}
	defer guard.Release()
	ctx = guard.Context
	sb, err := s.store.Get(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := s.checkNamespace(sb); err != nil {
		return err
	}
	if retry && sb.Status != models.StatusDeleting {
		return nil
	}
	if err := s.verifyTarget(ctx); err != nil {
		return err
	}
	// A failed cold recreation may have allocated resources even though its
	// release flag still preserves eligibility to retry from the saved spec.
	// Only a completed stop or an earlier confirmed deletion is exit proof.
	if sb.Status != models.StatusStopped && sb.Status != models.StatusDeleting {
		sb.WorkloadReleased = false
	}
	if !retry && sb.Status != models.StatusDeleting {
		sb.Status = models.StatusDeleting
		if err := s.store.Save(ctx, sb); err != nil {
			return err
		}
	}
	s.retireRunner(sb)
	parent := guard.Lifetime
	if retry {
		parent = ctx
	}
	bg, cancel := context.WithTimeout(parent, destroyDriverTimeout)
	defer cancel()
	attempted, awaitCommit, err := s.cleanupWorkload(bg, sb, retry)
	if !attempted {
		return err
	}
	if err != nil {
		sb.Error = err.Error()
		var pending *driver.CleanupPendingError
		if errors.As(err, &pending) && pending.WorkloadReleased {
			sb.WorkloadReleased = true
		}
		if _, ok := s.drv.(driver.PendingCleaner); ok && (pendingCreate(sb) || pendingReinstall(sb)) {
			return errors.Join(err, s.store.RecordDeleteError(bg, sb))
		}
		if saveErr := s.store.Save(bg, sb); saveErr != nil {
			return errors.Join(err, saveErr)
		}
		return err
	}
	if err := s.verifyTarget(bg); err != nil {
		return err
	}
	if awaitCommit {
		// An empty first DELETE cannot exclude a late commit. The durable
		// deleting row suppresses registration and survives replica failover.
		return ErrDeleteAwaitingCreate
	}
	if err := s.clearFileStop(bg, sb.ID); err != nil {
		return err
	}
	return s.store.Delete(bg, sb.ID)
}

// Preparing alone never sent a request. If it preserved a previous
// unconfirmed operation, that earlier write still needs confirmation.
func (s *SandboxService) cleanupWorkload(ctx context.Context, sb *models.Sandbox, retry bool) (attempted, awaitCommit bool, err error) {
	cleaner, ok := s.drv.(driver.PendingCleaner)
	creating := pendingCreate(sb)
	if creating && !ok {
		return false, false, errUnconfirmedCreate
	}
	if ok && (creating || pendingReinstall(sb)) {
		spec, err := loadSpec(sb)
		if err != nil {
			return false, false, err
		}
		if spec.CreateID != "" || spec.ReinstallID != "" || spec.Previous != nil {
			// A miss must be observed after the cancellation deadline.
			// Pod cleanup or finalizers may outlast the remaining window.
			inWindow := time.Since(sb.UpdatedAt) < s.cfg.FinalizeTimeout
			committed, err := cleaner.DestroyPendingTracked(ctx, spec, func(progress driver.Spec) error {
				next := *sb
				if err := saveSpec(&next, progress); err != nil {
					return err
				}
				return s.store.RecordDeleteProgress(ctx, &next)
			})
			return true, !committed && inWindow, err
		}
	}
	if retry {
		attempted, err := s.tryDestroy(ctx, sb.ID)
		return attempted, false, err
	}
	return true, false, s.drv.Destroy(ctx, sb.ID)
}

// ReconcileOnStartup reserves independent progress for recovery and
// cleanup. A slow finalizer cannot consume the observation worker's turn.
func (s *SandboxService) ReconcileOnStartup(ctx context.Context) {
	observe, remove, err := s.store.ReconcileIDs(ctx)
	if err != nil {
		if s.store.C == nil {
			s.retryInventory.Store(true)
		}
		log.Error().Err(err).Msg("reconcile: list records failed")
		return
	}
	var cleanup sync.WaitGroup
	if len(remove) > 0 {
		cleanup.Go(func() { s.scanIDs(ctx, "delete", remove, s.retryDelete) })
	}
	s.scanIDs(ctx, "observe", observe, s.reconcileOne)
	cleanup.Wait()
	log.Info().Int("count", len(observe)+len(remove)).Msg("reconcile complete")
}

func (s *SandboxService) scanIDs(ctx context.Context, name string, ids []string, visit func(context.Context, string)) {
	start := s.store.C.SweepStart(ctx, name, ids)
	var last string
	if s.store.C == nil && name != "observe" {
		// Startup and periodic cleanup share one local deletion cursor.
		if previous := s.deleteCursor.Load(); previous != nil {
			start = cluster.SweepAfter(ids, *previous)
		}
		defer func() {
			if last != "" {
				s.deleteCursor.Store(&last)
			}
		}()
	} else {
		defer func() { s.store.C.FinishSweep(ctx, name, last) }()
	}
	for i := range ids {
		if ctx.Err() != nil {
			// Local gateways run the full scan only at startup. Their cursor
			// starts at zero and subsequent ticks process just the deferred IDs.
			if s.store.C == nil && name == "observe" {
				for _, id := range ids[i:] {
					s.deferProbe(id)
				}
			}
			return
		}
		// A shared scan lasts two minutes. Leave time for other workloads
		// even when a provider never replies. Explicit deletes keep their
		// full deadline and still require confirmed removal.
		probe, cancel := context.WithTimeout(ctx, 20*time.Second)
		last = ids[(start+i)%len(ids)]
		visit(probe, last)
		cancel()
	}
}

func (s *SandboxService) retryDelete(ctx context.Context, id string) {
	if err := s.destroy(ctx, id, true); err != nil && !errors.Is(err, ErrDeleteAwaitingCreate) {
		log.Warn().Err(err).Str("sandbox_id", id).Msg("sandbox cleanup retry failed")
	}
}

func (s *SandboxService) retryDeletes(ctx context.Context) {
	remove, err := s.store.DeletingIDs(ctx)
	if err != nil {
		log.Warn().Err(err).Msg("list pending sandbox deletions")
		return
	}
	s.scanIDs(ctx, "orphan-delete", remove, s.retryDelete)
}
