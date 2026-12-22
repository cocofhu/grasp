// Package authtest provides database account fixtures for application tests.
package authtest

import (
	"testing"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/identity/accounts/fixtures"
)

func SeedAccount(t testing.TB, db *gorm.DB, username, password string, admin bool) {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if err := fixtures.CreateAccount(db, username, string(hash), admin); err != nil {
		t.Fatal(err)
	}
}
