// Package pricing exposes the installation settings consumed by reporting.
package pricing

import (
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/identity/installation/internal/store"
)

func UnknownModelAlias(db *gorm.DB) string {
	row, err := store.New(db).ReadInstallation()
	if err != nil {
		return ResolveUnknownModelDisplayName("")
	}
	return ResolveUnknownModelDisplayName(row.UnknownModelDisplayName)
}
func Read(db *gorm.DB) (string, time.Time, bool) { return store.New(db).ReadTokenPricingSetting() }
func Save(db *gorm.DB, value string) error {
	return store.New(db).SaveSetting(store.TokenPricingSettingKey, value)
}
