package services

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	"gorm.io/gorm"
)

func (s *SandboxService) loadRunNodeView(runID, nodeID string) (sandboxapi.RunNodeRecord, error) {
	row, err := runNodeSandboxRow(s.db, runID, nodeID)
	if err != nil {
		return sandboxapi.RunNodeRecord{}, err
	}
	return sandboxapi.RunNodeRecord{
		Name:         row.Name,
		Provisioning: row.Status == models.SandboxStatusCreating || row.Status == models.SandboxStatusPulling,
		View:         func(ctx context.Context) sandboxapi.View { return s.view(ctx, &row).PublicView() },
	}, nil
}

func (s *SandboxService) loadRunNodeLog(runID, nodeID string) sandboxapi.NodeLogRecord {
	var row models.Sandbox
	var err error
	if nodeID != "" {
		row, err = runNodeSandboxRow(s.db, runID, nodeID)
	} else {
		err = s.db.Where("run_id = ? AND purpose = ?", runID, "run").Order("updated_at desc").First(&row).Error
	}
	return sandboxapi.NodeLogRecord{
		Name:        row.Name,
		HasWorkload: err == nil,
		Archive: func() (string, error) {
			var rec models.SandboxLog
			query := s.db.Where("run_id = ?", runID)
			if nodeID != "" {
				query = query.Where("node_id = ?", nodeID)
			}
			if err := query.Order("updated_at desc").First(&rec).Error; err != nil {
				if row.Shared && row.Name != "" && s.db.Where("name = ?", row.Name).First(&rec).Error == nil {
					return rec.Content, nil
				}
				return "", gorm.ErrRecordNotFound
			}
			return rec.Content, nil
		},
	}
}
