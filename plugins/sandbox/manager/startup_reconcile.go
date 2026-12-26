package sandboxops

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// ProjectStartLease spans three renewal intervals. An abandoned allocation
// returns to the regular inventory check even without a further restart.
const ProjectStartLease = 90 * time.Second

// StartupReconciler observes project-owned guests. A process restart is never
// authority to delete a checkout or to wake a sleeping project.
type StartupReconciler struct {
	Records sandboxrecords.Records
	Gateway func() *gateway.Manager
	Ready   func(context.Context, *gateway.Sandbox) error
	Settled func(uint)
}

func (s StartupReconciler) ReconcileOnStartup(ctx context.Context) {
	if err := s.Records.ExpireStartLeases(ctx, ProjectStartLease); err != nil {
		return
	}
	rows, err := s.Records.StartupResidents()
	if err != nil {
		return
	}
	// Persist recovery intent before network I/O. A failed list must not
	// strand an interrupted allocation or include a later, live create.
	for i := range rows {
		row := &rows[i]
		if row.StartState == sandboxstate.SandboxStartAllocating || row.CleanupPending || row.RecoveryPhase != sandboxstate.SandboxRecoveryPhaseUnset {
			continue
		}
		if row.Status == sandboxstate.SandboxStatusCreating || row.Status == sandboxstate.SandboxStatusPulling {
			if err := s.Records.CheckStart(row.ID, row.Name, row.Error); err == nil {
				row.StartState = sandboxstate.SandboxStartChecking
			}
		}
	}
	s.reconcile(ctx, rows)
}

// CheckAllocation handles a lost create response. Keep the original name and
// its quota until the gateway accounts for the reservation.
func (s StartupReconciler) CheckAllocation(ctx context.Context, row sandboxrecord.Resident, cause string) {
	if err := s.Records.CheckStart(row.ID, row.Name, cause); err != nil {
		return
	}
	row.StartState, row.Error = sandboxstate.SandboxStartChecking, cause
	s.reconcile(ctx, []sandboxrecord.Resident{row})
}

// RetryStarts reports whether any uncertain reservations needed a recheck.
func (s StartupReconciler) RetryStarts(ctx context.Context) bool {
	if err := s.Records.ExpireStartLeases(ctx, ProjectStartLease); err != nil {
		return false
	}
	rows, err := s.Records.PendingStarts()
	if err != nil || len(rows) == 0 {
		return false
	}
	s.reconcile(ctx, rows)
	return true
}

func (s StartupReconciler) reconcile(ctx context.Context, rows []sandboxrecord.Resident) {
	mgr := s.Gateway()
	if mgr == nil || mgr.Gateway() == nil || ctx.Err() != nil {
		return
	}
	inventory := mgr.ManagedInventory(ctx)
	guests := inventory.Guests
	actual := map[string]*gateway.GWSandbox{}
	for i := range guests {
		guest := &guests[i]
		actual[guest.ID] = guest
		if alias := guest.Labels[gateway.CorrelationNameKey()]; alias != "" {
			actual[alias] = guest
		}
	}
	for i := range rows {
		row := &rows[i]
		if ctx.Err() != nil {
			return
		}
		if row.ProjectID == "" || row.CleanupPending || row.RecoveryPhase != sandboxstate.SandboxRecoveryPhaseUnset {
			continue
		}
		if row.StartState == sandboxstate.SandboxStartLate {
			s.discardLate(ctx, mgr, inventory, row)
			continue
		}
		if row.StartState == sandboxstate.SandboxStartDiscarding {
			s.DiscardRejected(ctx, row.ID, row.Name)
			continue
		}
		if row.StartState != sandboxstate.SandboxStartChecking && row.Status != sandboxstate.SandboxStatusRunning {
			continue
		}
		// A missing pool may still own an unacknowledged reservation.
		if actual[row.Name] == nil && !inventory.Observed(row.Name) {
			continue
		}
		if s.observe(ctx, mgr, row, actual[row.Name]) && s.Settled != nil {
			s.Settled(row.ID)
		}
	}
}

// DiscardLate verifies a late guest using the same inventory as restart.
func (s StartupReconciler) DiscardLate(ctx context.Context, row sandboxrecord.Resident) {
	s.reconcile(ctx, []sandboxrecord.Resident{row})
}

func (s StartupReconciler) discardLate(ctx context.Context, mgr *gateway.Manager, inventory gateway.Inventory, row *sandboxrecord.Resident) {
	reservation := row.LateReservation()
	if reservation == "" || !inventory.Observed(row.Name) {
		return
	}
	for _, guest := range inventory.Guests {
		if guest.ID != row.Name || guest.Labels[gateway.CorrelationNameKey()] != reservation {
			continue
		}
		if pending, err := s.Records.LateStartPending(ctx, row); err != nil || !pending {
			return
		}
		if err := mgr.DestroyByName(ctx, row.Name); err != nil && !gateway.GatewayRecordMissing(err) {
			return
		}
		break
	}
	// An authoritative list without the exact owned guest also settles
	// the claim. Never delete a different guest sharing just one label.
	_ = s.Records.FinishLateStart(ctx, row)
}

// DiscardRejected retries only a previously claimed, immutable gateway ID.
// The project retains its slot until the provider acknowledges removal.
func (s StartupReconciler) DiscardRejected(ctx context.Context, id uint, name string) {
	if err := s.Gateway().DestroyByName(ctx, name); err != nil && !gateway.GatewayRecordMissing(err) {
		return
	}
	changed, err := s.Records.FinishRejectedStart(id, name)
	if err == nil && changed && s.Settled != nil {
		s.Settled(id)
	}
}

func (s StartupReconciler) observe(ctx context.Context, mgr *gateway.Manager, row *sandboxrecord.Resident, guest *gateway.GWSandbox) bool {
	checking := row.StartState == sandboxstate.SandboxStartChecking
	if guest == nil {
		if !checking || !mgr.CloseReservation(ctx, row.Name) {
			return false
		}
		reason := row.Error
		if reason == "" {
			reason = "interrupted project allocation"
		}
		changed, err := s.Records.FailStart(row.ID, row.Name, reason, true)
		return err == nil && changed
	}
	// A disconnected Runtime also appears to be starting. The provider
	// may have stopped since the Runner last refreshed its inventory.
	if guest.Status == sandboxstate.SandboxGatewayPulling || (guest.Status == sandboxstate.SandboxGatewayCreating && !guest.RuntimeOffline) {
		return false
	}
	status, err := mgr.ProbeStatus(ctx, guest.ID)
	if err != nil {
		return false
	}
	switch status {
	case string(sandboxstate.SandboxObservationRunning):
		return s.attach(ctx, mgr, row, guest.ID)
	case string(sandboxstate.SandboxObservationStopped), string(sandboxstate.SandboxObservationExited):
		if checking {
			return s.Records.AdoptPausedStart(row.ID, row.Name, guest.ID)
		}
		return s.Records.RecordPaused(row)
	case string(sandboxstate.SandboxObservationNotFound), string(sandboxstate.SandboxObservationError):
		reason := "guest status: " + status
		if !checking {
			changed, err := s.Records.FailReconnect(row, reason)
			return err == nil && changed
		}
		released := status == string(sandboxstate.SandboxObservationNotFound)
		if !released && row.Status == sandboxstate.SandboxStatusError {
			return false
		}
		changed, err := s.Records.FailStart(row.ID, row.Name, reason, released)
		return err == nil && changed
	}
	return false
}

func (s StartupReconciler) attach(ctx context.Context, mgr *gateway.Manager, row *sandboxrecord.Resident, name string) bool {
	sb, err := mgr.Attach(ctx, name)
	if err != nil {
		return false
	}
	services := ServicesFor(sb)
	if row.StartState != sandboxstate.SandboxStartChecking {
		changed, err := s.Records.ReconnectResident(row, name, services)
		return err == nil && changed
	}
	// A running provider guest may still be preparing its checkout.
	if s.Ready != nil {
		probe, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		sb.Password = row.Token
		if s.Ready(probe, sb) != nil {
			return false
		}
	}
	now, err := s.Records.ActivityTime(ctx)
	if err != nil {
		return false
	}
	changed, err := s.Records.CompleteStart(row.ID, row.Name, name, services, row.GitBindingsFingerprint, now)
	return err == nil && changed
}
