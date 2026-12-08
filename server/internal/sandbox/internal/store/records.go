package store

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	"gorm.io/gorm"
)

type Records struct{ db database.Handle }

func NewRecords(db *gorm.DB) *Records { return &Records{db: database.NewHandle(db)} }

// connection preserves the GORM session supplied by the caller. Operations
// that have their own request context continue applying it to this session.
func (s *Records) connection() *gorm.DB { return s.db.For(context.Background()) }

func Tables() []any { return []any{&models.Sandbox{}, &models.SandboxLog{}} }

// Get loads the persisted sandbox without consulting the gateway.
func (s *Records) Get(id uint) (*sandboxrecord.Resident, error) {
	var row models.Sandbox
	if err := s.connection().First(&row, id).Error; err != nil {
		return nil, err
	}
	resident := sandboxrecord.Resident(row)
	return &resident, nil
}

func (s *Records) ByName(name string) (*sandboxrecord.Resident, error) {
	var row models.Sandbox
	if err := s.connection().Where("name = ?", name).First(&row).Error; err != nil {
		return nil, err
	}
	resident := sandboxrecord.Resident(row)
	return &resident, nil
}

func (s *Records) List() ([]sandboxrecord.Resident, error) {
	return readResidents(s.connection().Order("created_at desc"))
}

func (s *Records) ForRun(runID string) ([]sandboxrecord.Resident, error) {
	return readResidents(s.connection().Where("run_id = ? AND purpose = ?", runID, "run"))
}

func readResidents(q *gorm.DB) ([]sandboxrecord.Resident, error) {
	var rows []models.Sandbox
	err := q.Find(&rows).Error
	if rows == nil {
		return nil, err
	}
	residents := make([]sandboxrecord.Resident, len(rows))
	for i, row := range rows {
		residents[i] = sandboxrecord.Resident(row)
	}
	return residents, err
}

func (s *Records) LatestForRun(runID string) (sandboxrecord.Resident, error) {
	var row models.Sandbox
	err := s.connection().Where("run_id = ? AND purpose = ?", runID, "run").Order("updated_at desc").First(&row).Error
	return sandboxrecord.Resident(row), err
}

// RunNode selects the most recent record specific to the node. When none is
// present, it looks for the run's shared sandbox.
func (s *Records) RunNode(runID, nodeID string) (sandboxrecord.Resident, error) {
	row, err := s.runNode(runID, nodeID)
	return sandboxrecord.Resident(row), err
}

func (s *Records) runNode(runID, nodeID string) (models.Sandbox, error) {
	var row models.Sandbox
	err := s.connection().Where("run_id = ? AND node_id = ? AND purpose = ?", runID, nodeID, "run").
		Order("updated_at desc").First(&row).Error
	if err == nil || runID == "" {
		return row, err
	}
	var shared models.Sandbox
	if s.connection().Where("run_id = ? AND purpose = ? AND shared = ?", runID, "run", true).
		Order("updated_at desc").First(&shared).Error != nil {
		return row, err
	}
	return shared, nil
}

func (s *Records) IDByName(name string) uint {
	var row models.Sandbox
	if s.connection().Select("id").Where("name = ?", name).First(&row).Error != nil {
		return 0
	}
	return row.ID
}

func (s *Records) Touch(id uint, at time.Time) error {
	return s.connection().Model(&models.Sandbox{}).Where("id = ? AND status NOT IN ?", id,
		[]string{string(models.SandboxStatusSaving), string(models.SandboxStatusStopped), string(models.SandboxStatusDeleting)}).
		Update("last_active_at", at).Error
}

func (s *Records) MarkModelActivity(id uint, at time.Time) error {
	return s.connection().Model(&models.Sandbox{}).Where("id = ? AND status <> ?", id, models.SandboxStatusDeleting).
		Updates(map[string]any{"model_active_at": at, "last_active_at": at}).Error
}

func (s *Records) BeginRemoval(id uint) error {
	return s.connection().Model(&models.Sandbox{}).Where("id = ?", id).Updates(map[string]any{
		"cleanup_pending": true, "status": models.SandboxStatusDeleting,
	}).Error
}

func (s *Records) MarkReleased(id uint) error {
	return s.connection().Model(&models.Sandbox{}).Where("id = ?", id).Update("status", models.SandboxStatusStopped).Error
}

func (s *Records) Delete(id uint) error {
	return s.connection().Delete(&models.Sandbox{}, id).Error
}
