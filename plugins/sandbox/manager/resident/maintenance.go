package resident

import (
	"context"
	"fmt"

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
	return nil
}
