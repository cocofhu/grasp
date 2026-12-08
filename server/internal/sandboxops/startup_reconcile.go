package sandboxops

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/rs/zerolog/log"
)

// StartupReconciler matches retained residents to live gateway workloads.
type StartupReconciler struct {
	Records *sandboxrecords.Records

	Gateway       func() *sandbox.Manager
	ReconcileSolo func(context.Context, *sandboxrecord.Resident, map[string]bool, map[string]bool)
	Activate      func(string)
	Archive       func(context.Context, string)
	Cancel        func(context.Context, uint) error
}

// ReconcileOnStartup syncs DB rows with live gateway state after a restart and
// drops orphan managed sandboxes not tracked in the DB. Dropping a local row
// always Destroy()s the gateway instance first so sandbox_gateway.sandboxes
// (and the workload it protects) cannot outlive the platform list.
//
// adopted names run sandboxes the engine will reattach: they stay in use with
// no destroy deadline. Run sandboxes are never Attach()ed here, because Attach
// pushes a newer runtime bundle and restarts an idle bridge, which would drop
// the agent session the engine is about to reconnect to.
func (s StartupReconciler) ReconcileOnStartup(ctx context.Context, adopted map[string]bool) {
	rows, err := s.Records.StartupResidents()
	if err != nil {
		return
	}
	// tracked = gateway ids / names that must survive the orphan pass.
	// Only rows we keep are recorded — recycled names must not block Destroy.
	tracked := map[string]bool{}
	// protectedCorr = Names of kept Solo rows, which may still be placeholders;
	// orphan pass skips gateway sandboxes labeled grasp.name=<placeholder>.
	protectedCorr := map[string]bool{}
	for i := range rows {
		row := &rows[i]
		// Only workflow runs and Solo sessions own sandboxes; any other row has
		// no owner left to resume or release it.
		if row.Purpose != models.SandboxPurposeRun && row.Purpose != models.SandboxPurposeSolo {
			s.Drop(ctx, row)
			continue
		}
		if row.CleanupPending || row.RecoveryKind != models.SandboxRecoveryKindUnset || len(row.RecoveryPoints) > 0 || row.Status == models.SandboxStatusStopped || row.Status == models.SandboxStatusSaving || row.Status == models.SandboxStatusResuming {
			tracked[row.Name] = true
			continue
		}
		if row.Purpose == models.SandboxPurposeRun {
			s.reconcileRunSandbox(ctx, row, adopted[row.Name], tracked)
			continue
		}
		s.ReconcileSolo(ctx, row, tracked, protectedCorr)
	}
	// Recycle managed gateway sandboxes with no surviving local Name (g1.3).
	managed, err := s.Gateway().ListManaged(ctx)
	if err != nil {
		return
	}
	corrKey := sandbox.CorrelationNameKey()
	for i := range managed {
		sb := &managed[i]
		if tracked[sb.ID] {
			continue
		}
		if corr := sb.Labels[corrKey]; corr != "" && protectedCorr[corr] {
			continue
		}
		_ = s.Gateway().DestroyByName(ctx, sb.ID)
		log.Info().Str("name", sb.ID).Msg("destroyed orphan sandbox container")
	}
}

// reconcileRunSandbox keeps a live per-run node sandbox across a restart. An
// adopted one is marked in use for the reattaching driver; other live rows
// start the shared idle interval. Missing rows remain available for diagnosis.
func (s StartupReconciler) reconcileRunSandbox(ctx context.Context, row *sandboxrecord.Resident, adopted bool, tracked map[string]bool) {
	status, err := s.Gateway().ProbeStatus(ctx, row.Name)
	if sandbox.GatewayRecordMissing(err) {
		status, err = "not_found", nil
	}
	if err != nil {
		tracked[row.Name] = true
		log.Warn().Err(err).Str("name", row.Name).Msg("run sandbox status unavailable; retaining sandbox")
		return
	}
	if status != string(models.SandboxObservationRunning) {
		tracked[row.Name] = true
		return
	}
	tracked[row.Name] = true
	if adopted {
		s.Activate(row.Name)
		return
	}
	// The persisted model interval continues; a restart is not model activity.
	s.Archive(ctx, row.Name)
}

// Drop tears down the gateway instance (by Name and by
// grasp.name correlation) then deletes the local list row.
func (s StartupReconciler) Drop(ctx context.Context, row *sandboxrecord.Resident) {
	if err := s.Cancel(ctx, row.ID); err != nil {
		log.Warn().Err(err).Str("name", row.Name).Msg("sandbox cleanup retained for retry")
	}
}
