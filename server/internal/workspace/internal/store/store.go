// Package store persists the singleton workspace profile and setting overrides.
package store

import (
	"context"
	"errors"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/workspace/api"
	"gorm.io/gorm"
)

const TokenPricingSettingKey = "token_pricing"

type Store struct {
	db *gorm.DB
}

func New(db *gorm.DB) Store { return Store{db: db} }

func (s Store) Configured() bool { return s.db != nil }

func (s Store) Context() context.Context { return s.db.Statement.Context }

func (s Store) ReadWorkspace() (models.Workspace, error) {
	var row models.Workspace
	if err := s.db.First(&row, "id = ?", models.WorkspaceID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return models.Workspace{}, api.ErrWorkspaceMissing
		}
		return models.Workspace{}, err
	}
	return row, nil
}

func (s Store) SaveWorkspace(row *models.Workspace) error {
	return s.db.Save(row).Error
}

func (s Store) ReadSetting(key string) (string, error) {
	var row models.Setting
	err := s.db.First(&row, map[string]any{"key": key}).Error
	return row.Value, err
}

func (s Store) SaveSetting(key, value string) error {
	return s.db.Save(&models.Setting{Key: key, Value: value, UpdatedAt: time.Now()}).Error
}

func (s Store) SettingsTransaction(write func(Store) error) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		return write(New(tx))
	})
}

func (s Store) ReadTokenPricingSetting() (string, time.Time, bool) {
	if s.db == nil {
		return "", time.Time{}, false
	}
	var row models.Setting
	if err := s.db.Where(&models.Setting{Key: TokenPricingSettingKey}).Limit(1).Find(&row).Error; err != nil || row.Key == "" {
		return "", time.Time{}, false
	}
	return row.Value, row.UpdatedAt, true
}
