// Package schema registers and seeds the persistent identity tables.
package schema

import (
	"crypto/rand"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/internal/identity/internal/store"
)

// Tables returns the account and SSH key tables for a fresh installation.
func Tables() (identityTables, sshKeyTables []any) {
	return []any{&store.Installation{}, &store.Account{}, &store.Session{}},
		[]any{&store.UserSSHKey{}}
}

// SeedInstallation reserves the installation singleton inside schema startup.
func SeedInstallation(db *gorm.DB) error {
	state := store.Installation{ID: store.InstallationRowID, Identity: strings.ToLower(rand.Text())}
	return db.Clauses(clause.OnConflict{DoNothing: true}).Create(&state).Error
}
