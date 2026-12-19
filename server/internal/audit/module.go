// Package audit binds the audit application to workspace callers.
package audit

import (
	"github.com/cocofhu/grasp/internal/audit/internal/app"
	"gorm.io/gorm"
)

// Service is the database-backed implementation of the audit contract.
type Service = app.Service

func New(db *gorm.DB) *Service { return app.New(db) }
