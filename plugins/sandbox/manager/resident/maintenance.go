package resident

import (
	"context"
	"fmt"

	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// PrepareInstallationMaintenance uses the same backup and busy checks as
// explicit suspension. No guest is deleted when persistence fails.
func (s *Service) PrepareInstallationMaintenance(ctx context.Context) error {
	rows, err := sandboxrecords.NewRecords(s.db).RunningResidents()
	if err != nil {
		return err
	}
	for _, row := range rows {
		if s.externalInUse(&row) {
			return fmt.Errorf("sandbox %d has an open external connection", row.ID)
		}
		if err := s.Reclaim(ctx, row.ID); err != nil {
			return fmt.Errorf("save project sandbox %d: %w", row.ID, err)
		}
	}
	return s.CheckInstallationMaintenance(ctx)
}

// CheckInstallationMaintenance is read-only. A concurrent save is invisible
// to RunningResidents, and can still fail back to running after our scan.
func (s *Service) CheckInstallationMaintenance(ctx context.Context) error {
	rows, err := sandboxrecords.NewRecords(s.db.WithContext(ctx)).StartupResidents()
	if err != nil {
		return err
	}
	for _, row := range rows {
		// A failed restore can leave a live guest in error. Only a released
		// launch reservation confirms that no guest remains for that failure.
		stopped := row.Status == sandboxstate.SandboxStatusStopped && row.StartState == sandboxstate.SandboxStartNormal
		released := row.Status == sandboxstate.SandboxStatusError && row.StartState == sandboxstate.SandboxStartReleased
		if (!stopped && !released) || row.RecoveryPhase != sandboxstate.SandboxRecoveryPhaseUnset || row.CleanupPending {
			return fmt.Errorf("sandbox %d not archived (status %s)", row.ID, row.Status)
		}
	}
	return ctx.Err()
}
