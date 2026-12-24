// Package store persists the singleton installation profile and setting overrides.
package store

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/identity/installation/api"
	"github.com/cocofhu/grasp/plugins/identity/installation/api/capacity"
	installationschema "github.com/cocofhu/grasp/plugins/identity/installation/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

const TokenPricingSettingKey = "token_pricing"

type Store struct {
	db database.Handle
}

func New(db *gorm.DB) Store { return Store{db: database.NewHandle(db)} }

func (s Store) Configured() bool { return s.db.For(context.Background()) != nil }

func (s Store) Context() context.Context { return s.db.For(context.Background()).Statement.Context }

func (s Store) ReadInstallation() (installationschema.InstallationProfile, error) {
	var row installationschema.InstallationProfile
	if err := s.db.For(context.Background()).First(&row, "id = ?", installationschema.InstallationID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return installationschema.InstallationProfile{}, api.ErrInstallationMissing
		}
		return installationschema.InstallationProfile{}, err
	}
	return row, nil
}

func (s Store) SaveInstallation(row *installationschema.InstallationProfile) error {
	return s.db.For(context.Background()).Save(row).Error
}

func (s Store) ReadSetting(key string) (string, error) {
	var row installationschema.Setting
	err := s.db.For(context.Background()).First(&row, map[string]any{"key": key}).Error
	return row.Value, err
}

// ReadSettings reads a committed set of overrides in one statement.
func (s Store) ReadSettings(ctx context.Context, keys []string) (map[string]string, error) {
	var rows []installationschema.Setting
	if err := s.db.For(ctx).WithContext(ctx).Find(&rows, map[string]any{"key": keys}).Error; err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		out[row.Key] = row.Value
	}
	return out, nil
}

func (s Store) SaveSetting(key, value string) error {
	return s.db.For(context.Background()).Save(&installationschema.Setting{Key: key, Value: value, UpdatedAt: time.Now()}).Error
}

func (s Store) SettingsTransaction(write func(Store) error) error {
	return s.db.For(context.Background()).Transaction(func(tx *gorm.DB) error {
		if err := capacity.NewLock(tx).Acquire(tx.Statement.Context); err != nil {
			return err
		}
		return write(New(tx))
	})
}

func (s Store) ReadTokenPricingSetting() (string, time.Time, bool) {
	db := s.db.For(context.Background())
	if db == nil {
		return "", time.Time{}, false
	}
	var row installationschema.Setting
	if err := db.Where(&installationschema.Setting{Key: TokenPricingSettingKey}).Limit(1).Find(&row).Error; err != nil || row.Key == "" {
		return "", time.Time{}, false
	}
	return row.Value, row.UpdatedAt, true
}
