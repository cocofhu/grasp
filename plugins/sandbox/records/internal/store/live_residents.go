package store

import (
	"context"

	"gorm.io/gorm"

	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

// SQL comparisons also exclude an unbound (NULL) project ID.
const projectBinding = "project_id <> '' AND project_owner <> ''"

func (s *Records) RunningResidents() ([]sandboxrecord.Resident, error) {
	return readResidents(s.connection().Where(projectBinding).Where("status = ?", sandboxstate.SandboxStatusRunning))
}

// RunningOwnedIDs limits manual cleanup to the requesting owner. The caller
// reloads each resident under its recovery lock before attempting a save.
func (s *Records) RunningOwnedIDs(ctx context.Context, owner string) ([]uint, error) {
	if owner == "" {
		return nil, nil
	}
	var rows []struct {
		ID           uint
		ProjectOwner string
	}
	err := s.owned(ctx, owner).Model(&sandboxschema.Sandbox{}).Select("id", "project_owner").
		Where("status = ?", sandboxstate.SandboxStatusRunning).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	ids := make([]uint, 0, len(rows))
	for _, row := range rows {
		if row.ProjectOwner == owner {
			ids = append(ids, row.ID)
		}
	}
	return ids, nil
}

func (s *Records) IdleSweepResidents() ([]sandboxrecord.Resident, error) {
	return readResidents(s.connection().Where(projectBinding).Where("status = ? AND cleanup_pending = ?", sandboxstate.SandboxStatusRunning, false))
}

// Only explicit late-start claims can join startup cleanup without a project.
func (s *Records) startupRows() *gorm.DB {
	return s.connection().Where("("+projectBinding+") OR (project_owner = '' AND start_state = ?)", sandboxstate.SandboxStartLate)
}

func (s *Records) StartupResidents() ([]sandboxrecord.Resident, error) {
	return readResidents(s.startupRows())
}

func (s *Records) UpdatePulling(id uint) error {
	return s.connection().Model(&sandboxschema.Sandbox{}).Where("id = ? AND status IN ?", id,
		[]string{string(sandboxstate.SandboxStatusCreating), string(sandboxstate.SandboxStatusPulling)}).
		Updates(map[string]any{"status": sandboxstate.SandboxStatusPulling}).Error
}

func (s *Records) UpdateCreating(id uint) error {
	return s.connection().Model(&sandboxschema.Sandbox{}).Where("id = ? AND status = ?", id, sandboxstate.SandboxStatusPulling).
		Updates(map[string]any{"status": sandboxstate.SandboxStatusCreating}).Error
}

func (s *Records) RecordCleanupFailure(id uint, message string, workloadReleased bool) error {
	updates := map[string]any{"error": message}
	if workloadReleased {
		updates["status"] = sandboxstate.SandboxStatusStopped
	}
	return s.connection().Model(&sandboxschema.Sandbox{}).Where("id = ?", id).Updates(updates).Error
}

func (s *Records) RecoveringResidents() ([]sandboxrecord.Resident, error) {
	return readResidents(s.connection().Where(projectBinding).Where("start_state = ? AND status NOT IN ?", sandboxstate.SandboxStartNormal,
		[]string{string(sandboxstate.SandboxStatusRunning), string(sandboxstate.SandboxStatusCreating), string(sandboxstate.SandboxStatusPulling)}))
}

func (s *Records) PendingStarts() ([]sandboxrecord.Resident, error) {
	return readResidents(s.startupRows().Where("start_state IN ? AND cleanup_pending = ?", []sandboxstate.SandboxStartState{
		sandboxstate.SandboxStartChecking, sandboxstate.SandboxStartDiscarding, sandboxstate.SandboxStartLate,
	}, false))
}

// A guest can be replaced or enter recovery while a startup probe is in flight.
// Only publish the result if the allocation still matches that observation.
func (s *Records) runningAllocation(observed *sandboxrecord.Resident) *gorm.DB {
	return s.connection().Model(&sandboxschema.Sandbox{}).Where(projectBinding).
		Where("id = ? AND name = ? AND status = ? AND cleanup_pending = ?", observed.ID, observed.Name, sandboxstate.SandboxStatusRunning, false).
		Where("updated_at = ?", observed.UpdatedAt).
		Where("start_state = ? AND recovery_phase = ?", sandboxstate.SandboxStartNormal, sandboxstate.SandboxRecoveryPhaseUnset)
}

func (s *Records) ReconnectResident(observed *sandboxrecord.Resident, name string, services sandboxapi.ResidentServices) (bool, error) {
	result := s.runningAllocation(observed).Updates(map[string]any{
		"error": "", "name": name, "supports_acp": services.ACP, "supports_ide": services.IDE,
	})
	return result.RowsAffected == 1, result.Error
}

func (s *Records) FailReconnect(observed *sandboxrecord.Resident, message string) (bool, error) {
	result := s.runningAllocation(observed).Updates(map[string]any{"status": sandboxstate.SandboxStatusError, "error": message})
	return result.RowsAffected == 1, result.Error
}
