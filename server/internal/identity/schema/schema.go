// Package schema registers and seeds the persistent identity tables.
package schema

import (
	"crypto/rand"
	"strings"

	"github.com/cocofhu/grasp/internal/identity/compatrows"
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Tables returns the two identity table groups in their original migration order.
func Tables() (identityTables, sshKeyTables []any) {
	return []any{&compatrows.Installation{}, &compatrows.Account{}, &compatrows.Session{}, &compatrows.WorkflowAPIKey{}},
		[]any{&compatrows.UserSSHKey{}}
}

// SeedInstallation reserves the installation singleton inside schema startup.
func SeedInstallation(db *gorm.DB) error {
	state := compatrows.Installation{ID: models.InstallationRowID, Identity: strings.ToLower(rand.Text())}
	return db.Clauses(clause.OnConflict{DoNothing: true}).Create(&state).Error
}

// InstallationIdentity loads the identity assigned to this database.
func InstallationIdentity(db *gorm.DB) (string, error) {
	var state compatrows.Installation
	err := db.Take(&state, models.InstallationRowID).Error
	return state.Identity, err
}
