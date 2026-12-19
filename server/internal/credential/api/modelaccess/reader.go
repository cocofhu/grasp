// Package modelaccess exposes only the credential lookup needed for model selection.
package modelaccess

import (
	"context"
	"github.com/cocofhu/grasp/internal/credential/api"
	"github.com/cocofhu/grasp/internal/credential/internal/app"
	"gorm.io/gorm"
)

type Reader interface {
	ModelCredential(ctx context.Context, id, expectedTool string) (api.ModelCredential, error)
}

func New(db *gorm.DB) Reader { return app.NewCredentialService(db, nil) }
