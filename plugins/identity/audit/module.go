// Package audit binds the audit application to installation callers.
package audit

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/identity/audit/internal/app"
)

// Service is the database-backed implementation of the audit contract.
type Service = app.Service

func New(db *gorm.DB) *Service { return app.New(db) }
