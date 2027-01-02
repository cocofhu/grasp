package httpapi

import (
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/identity/accounts/api"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/internal/authcore"
)

func freshHTTPPorts(t *testing.T) (api.Auth, *gorm.DB) {
	t.Helper()
	db := databasetest.Temporary(t)
	s := auth.NewService(db, nil)
	s.Redis = redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	t.Cleanup(func() {
		if err := s.Redis.Close(); err != nil {
			t.Error(err)
		}
	})
	return s.Ports(), db
}
