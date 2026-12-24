// Package modelaccess provides credential lookup and locking for model connections.
package modelaccess

import (
	"context"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/internal/app"
)

type Reader interface {
	ModelCredential(ctx context.Context, id, expectedTool string) (api.ModelCredential, error)
}

func New(db *gorm.DB) Reader { return app.NewCredentialService(db, nil) }

// LockConnectionAccount takes the same account lock as removal and checks
// its current purpose before the caller writes a model connection.
func LockConnectionAccount(ctx context.Context, db *gorm.DB, id string) error {
	return app.LockConnectionAccount(ctx, db, id)
}
