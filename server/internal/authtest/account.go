// Package authtest provides database account fixtures for application tests.
package authtest

import (
	"testing"

	"github.com/cocofhu/grasp/internal/models"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

func SeedAccount(t testing.TB, db *gorm.DB, username, password string, admin bool) {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.Account{Username: username, PasswordHash: string(hash), IsAdmin: admin}).Error; err != nil {
		t.Fatal(err)
	}
}
