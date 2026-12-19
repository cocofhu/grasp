// Package store persists the singleton installation profile and setting overrides.
package store

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/installation/api"
	"github.com/cocofhu/grasp/internal/models"
)

const TokenPricingSettingKey = "token_pricing"

type Store struct {
	db database.Handle
}

func New(db *gorm.DB) Store { return Store{db: database.NewHandle(db)} }

func (s Store) Configured() bool { return s.db.For(context.Background()) != nil }

func (s Store) Context() context.Context { return s.db.For(context.Background()).Statement.Context }

func (s Store) ReadInstallation() (models.InstallationProfile, error) {
	var row models.InstallationProfile
	if err := s.db.For(context.Background()).First(&row, "id = ?", models.InstallationID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return models.InstallationProfile{}, api.ErrInstallationMissing
		}
		return models.InstallationProfile{}, err
	}
	return row, nil
}

func (s Store) SaveInstallation(row *models.InstallationProfile) error {
	return s.db.For(context.Background()).Save(row).Error
}

func (s Store) ReadSetting(key string) (string, error) {
	var row models.Setting
	err := s.db.For(context.Background()).First(&row, map[string]any{"key": key}).Error
	return row.Value, err
}

func (s Store) SaveSetting(key, value string) error {
	return s.db.For(context.Background()).Save(&models.Setting{Key: key, Value: value, UpdatedAt: time.Now()}).Error
}

func (s Store) SettingsTransaction(write func(Store) error) error {
	return s.db.For(context.Background()).Transaction(func(tx *gorm.DB) error {
		return write(New(tx))
	})
}

func (s Store) ReadTokenPricingSetting() (string, time.Time, bool) {
	db := s.db.For(context.Background())
	if db == nil {
		return "", time.Time{}, false
	}
	var row models.Setting
	if err := db.Where(&models.Setting{Key: TokenPricingSettingKey}).Limit(1).Find(&row).Error; err != nil || row.Key == "" {
		return "", time.Time{}, false
	}
	return row.Value, row.UpdatedAt, true
}
