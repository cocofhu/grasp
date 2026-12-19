// Package modelaccess exposes only the credential lookup needed for model selection.
package modelaccess

import (
	"context"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/credential/api"
	"github.com/cocofhu/grasp/internal/credential/internal/app"
)

type Reader interface {
	ModelCredential(ctx context.Context, id, expectedTool string) (api.ModelCredential, error)
}

func New(db *gorm.DB) Reader { return app.NewCredentialService(db, nil) }
