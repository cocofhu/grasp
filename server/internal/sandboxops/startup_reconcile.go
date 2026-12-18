package sandboxops

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// StartupReconciler observes folder-owned guests. A process restart is never
// authority to delete a checkout or to wake a sleeping folder.
type StartupReconciler struct {
	Records *sandboxrecords.Records
	Gateway func() *sandbox.Manager
}

func (s StartupReconciler) ReconcileOnStartup(ctx context.Context) {
	if s.Gateway() == nil {
		return
	}
	rows, err := s.Records.StartupResidents()
	if err != nil {
		return
	}
	guests, err := s.Gateway().ListManaged(ctx)
	if err != nil {
		return
	}
	actual := map[string]string{}
	for _, guest := range guests {
		actual[guest.ID] = guest.ID
		if alias := guest.Labels[sandbox.CorrelationNameKey()]; alias != "" {
			actual[alias] = guest.ID
		}
	}
	for i := range rows {
		row := &rows[i]
		if ctx.Err() != nil {
			return
		}
		if row.FolderID == nil || row.CleanupPending || row.RecoveryPhase != models.SandboxRecoveryPhaseUnset {
			continue
		}
		starting := row.Status == models.SandboxStatusCreating || row.Status == models.SandboxStatusPulling
		if !starting && row.Status != models.SandboxStatusRunning {
			continue
		}
		// The gateway may have started the container before the application
		// could replace the temporary name with its durable ID.
		name := actual[row.Name]
		if name == "" {
			if starting {
				_ = s.Records.FailStart(row.ID, "interrupted folder allocation", time.Now())
			}
			continue
		}
		if name != row.Name && s.Records.AdoptResidentName(row, name) != nil {
			continue
		}
		s.observe(ctx, row, name)
	}
}

func (s StartupReconciler) observe(ctx context.Context, row *sandboxrecord.Resident, name string) {
	status, err := s.Gateway().ProbeStatus(ctx, name)
	if err != nil {
		return
	}
	if status != string(models.SandboxObservationRunning) {
		s.Records.RecordSoloRecoveryFailure(row.ID, "guest status: "+status)
		return
	}
	sb, err := s.Gateway().AttachNoEnsure(ctx, name)
	if err != nil {
		return
	}
	_ = s.Records.RecordSoloRecovered(row.ID, sandboxapi.ResidentEndpoint{Host: sb.Host, ACPPort: sb.Port, CodeServerPort: sb.CodeServerPort})
}
