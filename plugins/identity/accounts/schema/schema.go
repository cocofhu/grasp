// Package schema registers and seeds the persistent identity tables.
package schema

import (
	"crypto/rand"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/plugins/identity/accounts/internal/store"
)

// Tables returns the account and SSH key tables for a fresh installation.
func Tables() []any {
	return []any{&store.Installation{}, &store.Account{}, &store.Session{}, &store.UserSSHKey{}}
}

// SeedInstallation reserves the installation singleton inside schema startup.
func SeedInstallation(db *gorm.DB) error {
	state := store.Installation{ID: store.InstallationRowID, Identity: strings.ToLower(rand.Text())}
	return db.Clauses(clause.OnConflict{DoNothing: true}).Create(&state).Error
}

// TenantID is the only source for routing an installation's storage.
func TenantID(db *gorm.DB) (string, error) {
	var row store.Installation
	err := db.Select("identity").Take(&row, store.InstallationRowID).Error
	return row.Identity, err
}
