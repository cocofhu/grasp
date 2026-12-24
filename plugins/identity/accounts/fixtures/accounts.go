// Package fixtures provides identity-owned row setup for tests.
package fixtures

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/identity/accounts/internal/store"
)

func CreateAccount(db *gorm.DB, username, passwordHash string, admin bool) error {
	return db.Create(&store.Account{Username: username, PasswordHash: passwordHash, IsAdmin: admin}).Error
}

// SetAdministrator enables the administrator role on a seeded test account.
func SetAdministrator(db *gorm.DB, username string) error {
	return db.Model(&store.Account{}).Where("username = ?", username).Update("is_admin", true).Error
}

// SessionTable provides the model used to create a session table in a test database.
func SessionTable() any { return &store.Session{} }

// SSHKeyTables provide the models required by an SSH identity test database.
func SSHKeyTables() []any {
	return []any{&store.UserSSHKey{}, &store.Account{}, &store.Session{}}
}
