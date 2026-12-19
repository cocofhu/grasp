// Package pricing exposes the workspace settings consumed by reporting.
package pricing

import (
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/workspace/internal/store"
)

func UnknownModelAlias(db *gorm.DB) string {
	row, err := store.New(db).ReadWorkspace()
	if err != nil {
		return ResolveUnknownModelDisplayName("")
	}
	return ResolveUnknownModelDisplayName(row.UnknownModelDisplayName)
}
func Read(db *gorm.DB) (string, time.Time, bool) { return store.New(db).ReadTokenPricingSetting() }
func Save(db *gorm.DB, value string) error {
	return store.New(db).SaveSetting(store.TokenPricingSettingKey, value)
}
