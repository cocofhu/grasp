package identity_test

import (
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	identity "github.com/cocofhu/grasp/plugins/identity/accounts"
	"github.com/cocofhu/grasp/plugins/identity/accounts/authtest"
	"github.com/cocofhu/grasp/plugins/identity/accounts/identitytest"
	"github.com/cocofhu/grasp/plugins/identity/accounts/internal/store"
	config "github.com/cocofhu/grasp/plugins/identity/settings"
)

func TestSessionsContract(t *testing.T) {
	t.Run("memory", func(t *testing.T) {
		identitytest.RunSessionsContract(t, func(_ *testing.T, accounts []identitytest.LoginAccount, ttl time.Duration) identitytest.SessionsFixture {
			return identitytest.NewSessions(accounts, ttl)
		})
	})
	t.Run("postgres", func(t *testing.T) {
		identitytest.RunSessionsContract(t, func(t *testing.T, accounts []identitytest.LoginAccount, ttl time.Duration) identitytest.SessionsFixture {
			t.Helper()
			db := databasetest.Temporary(t)
			for _, account := range accounts {
				authtest.SeedAccount(t, db, account.Username, account.Password, account.Admin)
			}
			cfg := &config.Config{Auth: config.AuthConfig{SessionTTL: ttl.String()}}
			return identitytest.SessionsFixture{
				Sessions: identity.NewAuth(db, func() *config.Config { return cfg }).Ports.Sessions,
				SetExpiry: func(id string, deadline time.Time) error {
					return db.Model(&store.Session{}).Where("id = ?", id).UpdateColumn("expires_at", deadline).Error
				},
			}
		})
	})
}
