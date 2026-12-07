package auth

import (
	"testing"

	"github.com/cocofhu/grasp/internal/identity/api"
	"gorm.io/gorm"
)

func freshHTTPPorts(t *testing.T) (api.Auth, *gorm.DB) {
	t.Helper()
	service, db := freshAuth(t)
	return service.Ports(), db
}
