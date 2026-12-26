// Package pricing provides access to the installation's stored price table and model alias.
package pricing

import (
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/identity/installation/internal/store"
)

type Settings struct{ store store.Store }

func New(db *gorm.DB) *Settings { return &Settings{store: store.New(db)} }

func (s *Settings) UnknownModelAlias() string {
	row, err := s.store.ReadInstallation()
	if err != nil {
		return ""
	}
	return row.UnknownModelDisplayName
}

func (s *Settings) Read() (string, time.Time, bool) { return s.store.ReadTokenPricingSetting() }

func (s *Settings) Save(value string) error {
	return s.store.SaveSetting(store.TokenPricingSettingKey, value)
}
