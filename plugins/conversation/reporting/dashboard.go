package reporting

import (
	"context"

	"gorm.io/gorm"
)

// Service reads token analytics, events and pricing for the installation.
type Service struct{ db *gorm.DB }

func New(db *gorm.DB) *Service { return &Service{db: db} }

// Dashboard computes the lightweight platform-status payload.
type Dashboard struct {
	db          *gorm.DB
	countActive func(context.Context) (int64, error)
}

// NewDashboard reports status, token totals and accounting.
func NewDashboard(db *gorm.DB, countActive func(context.Context) (int64, error)) *Dashboard {
	return &Dashboard{db: db, countActive: countActive}
}
