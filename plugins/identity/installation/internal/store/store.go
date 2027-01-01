// Package store persists the system profile, branding and pricing.
package store

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/plugins/identity/installation/api"
	installationschema "github.com/cocofhu/grasp/plugins/identity/installation/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

const TokenPricingSettingKey = "token_pricing"

type Store struct {
	db database.Handle
}

func New(db *gorm.DB) Store { return Store{db: database.NewHandle(db)} }

func (s Store) Context() context.Context { return s.db.For(context.Background()).Statement.Context }

func (s Store) ReadInstallation() (api.Profile, error) {
	var rows []installationschema.Setting
	keys := []string{installationschema.KeySystemName, installationschema.KeySystemDescription, installationschema.KeyUnknownModelDisplayName}
	if err := s.db.For(context.Background()).Find(&rows, map[string]any{"key": keys}).Error; err != nil {
		return api.Profile{}, err
	}
	var profile api.Profile
	for _, row := range rows {
		switch row.Key {
		case installationschema.KeySystemName:
			profile.Name = row.Value
			profile.CreatedAt = row.CreatedAt
		case installationschema.KeySystemDescription:
			profile.Description = row.Value
		case installationschema.KeyUnknownModelDisplayName:
			profile.UnknownModelDisplayName = row.Value
		}
		if row.UpdatedAt.After(profile.UpdatedAt) {
			profile.UpdatedAt = row.UpdatedAt
		}
	}
	if profile.Name == "" {
		return api.Profile{}, api.ErrInstallationMissing
	}
	return profile, nil
}

// Brand reads both fields from one database snapshot.
func (s Store) Brand() (api.BrandSettings, error) {
	var rows []installationschema.Setting
	keys := []string{api.KeyBrandProductName, api.KeyBrandHomeSubtitle}
	if err := s.db.For(context.Background()).Find(&rows, map[string]any{"key": keys}).Error; err != nil {
		return api.BrandSettings{}, err
	}
	var brand api.BrandSettings
	for _, row := range rows {
		switch row.Key {
		case api.KeyBrandProductName:
			brand.ProductName = row.Value
		case api.KeyBrandHomeSubtitle:
			brand.HomeSubtitle = row.Value
		}
	}
	return brand, nil
}

func (s Store) SaveSetting(key, value string) error {
	return s.db.For(context.Background()).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
	}).Create(&installationschema.Setting{Key: key, Value: value}).Error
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
	var row installationschema.Setting
	if err := db.Where(&installationschema.Setting{Key: TokenPricingSettingKey}).Limit(1).Find(&row).Error; err != nil || row.Key == "" {
		return "", time.Time{}, false
	}
	return row.Value, row.UpdatedAt, true
}
