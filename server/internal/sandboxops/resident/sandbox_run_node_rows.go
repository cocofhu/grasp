package resident

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
)

func (s *Service) loadRunNodeView(runID, nodeID string) (sandboxapi.RunNodeRecord, error) {
	row, err := sandboxrecords.ReadRunNode(s.db, runID, nodeID)
	if err != nil {
		return sandboxapi.RunNodeRecord{}, err
	}
	return sandboxapi.RunNodeRecord{
		Name:         row.Name,
		Provisioning: row.Status == models.SandboxStatusCreating || row.Status == models.SandboxStatusPulling,
		View:         func(ctx context.Context) sandboxapi.View { return s.view(ctx, &row).PublicView() },
	}, nil
}

func (s *Service) loadRunNodeLog(runID, nodeID string) sandboxapi.NodeLogRecord {
	var row sandboxrecord.Resident
	var err error
	if nodeID != "" {
		row, err = sandboxrecords.ReadRunNode(s.db, runID, nodeID)
	} else {
		row, err = sandboxrecords.NewRecords(s.db).LatestForRun(runID)
	}
	return sandboxapi.NodeLogRecord{
		Name:        row.Name,
		HasWorkload: err == nil,
		Archive: func() (string, error) {
			return sandboxrecords.NewRecords(s.db).ReadNodeArchive(runID, nodeID, row)
		},
	}
}
