// Package fixtures provides identity-owned row setup for tests.
package fixtures

import (
	"github.com/cocofhu/grasp/internal/identity/compatrows"
	"gorm.io/gorm"
)

func CreateAccount(db *gorm.DB, username, passwordHash string, admin bool) error {
	return db.Create(&compatrows.Account{Username: username, PasswordHash: passwordHash, IsAdmin: admin}).Error
}
