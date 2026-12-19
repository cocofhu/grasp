package store

import (
	"context"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/api/record"
	"gorm.io/gorm"
)

type Records struct{ db database.Handle }

func NewRecords(db *gorm.DB) *Records { return &Records{db: database.NewHandle(db)} }

// connection preserves the supplied GORM session for operations without a request context.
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

// DataPlanePassword resolves only the credential needed for a gateway dial.
// An empty name or failed lookup must never select another sandbox.
func (s *Records) DataPlanePassword(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	var row models.Sandbox
	if err := s.connection().Select("token").Where("name = ?", name).First(&row).Error; err != nil {
		return ""
	}
	return row.Token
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
