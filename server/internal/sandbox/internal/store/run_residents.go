package store

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
)

func (s *Records) CreateRunPlaceholder(ctx context.Context, info sandboxapi.RunRegistration, at time.Time) error {
	row := &sandboxrecord.Resident{
		Name: info.Name, Profile: info.Profile, Purpose: models.SandboxPurposeRun, Status: models.SandboxStatusCreating,
		RepoURL: info.RepoURL, RunID: info.RunID, WorkflowID: info.WorkflowID, WorkflowName: info.WorkflowName,
		NodeID: info.NodeID, HomeDir: info.HomeDir, Token: info.Token, Shared: info.Shared, LastActiveAt: &at, ModelActiveAt: &at,
	}
	return s.InsertAdmitted(ctx, row)
}

// RegisterRunningRun adopts a creating or pulling placeholder, otherwise it upserts by name.
func (s *Records) RegisterRunningRun(info sandboxapi.RunRegistration, updatedAt, activeAt, modelActiveAt time.Time) (replaced string, adopted bool, err error) {
	fields := map[string]any{
		"name": info.Name, "profile": info.Profile, "purpose": "run",
		"status": models.SandboxStatusRunning, "host": info.Host, "acp_port": info.ACPPort, "code_server_port": info.CodeServerPort,
		"repo_url": info.RepoURL, "run_id": info.RunID, "workflow_id": info.WorkflowID, "workflow_name": info.WorkflowName,
		"node_id": info.NodeID, "home_dir": info.HomeDir, "error": "",
		"updated_at": updatedAt, "last_active_at": activeAt, "model_active_at": modelActiveAt,
	}
	if info.Token != "" {
		fields["token"] = info.Token
	}
	if info.Shared {
		fields["shared"] = true
	}
	var existing models.Sandbox
	db := s.connection()
	err = db.Where("run_id = ? AND node_id = ? AND purpose = ? AND status IN ?",
		info.RunID, info.NodeID, "run", []string{string(models.SandboxStatusCreating), string(models.SandboxStatusPulling)}).
		Order("updated_at desc").First(&existing).Error
	if err == nil {
		err = db.Model(&models.Sandbox{}).Where("id = ?", existing.ID).Updates(fields).Error
		return existing.Name, true, err
	}
	err = db.Where(models.Sandbox{Name: info.Name}).Assign(fields).FirstOrCreate(&models.Sandbox{}).Error
	return "", false, err
}

func (s *Records) RunResidentIDs(runID string) ([]uint, error) {
	var rows []models.Sandbox
	if err := s.connection().Select("id").Where("run_id = ? AND purpose = ?", runID, "run").Find(&rows).Error; err != nil {
		return nil, err
	}
	ids := make([]uint, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	return ids, nil
}

// CancelRunResidents makes intent durable for the entire Run before provider cleanup.
func (s *Records) CancelRunResidents(ctx context.Context, runID string) ([]sandboxapi.RunCleanupResident, error) {
	var rows []models.Sandbox
	db := s.connection().WithContext(ctx)
	if err := db.Where("run_id = ?", runID).Find(&rows).Error; err != nil {
		return nil, err
	}
	if err := db.Model(&models.Sandbox{}).Where("run_id = ?", runID).Update("cleanup_pending", true).Error; err != nil {
		return nil, err
	}
	residents := make([]sandboxapi.RunCleanupResident, len(rows))
	for i, row := range rows {
		residents[i] = sandboxapi.RunCleanupResident{ID: row.ID, Name: row.Name}
	}
	return residents, nil
}
