package reporting

import (
	solo "github.com/cocofhu/grasp/internal/solo/api/storage"
	"gorm.io/gorm"
)

// Service reads token analytics, events and pricing for the workspace.
type Service struct{ db *gorm.DB }

func New(db *gorm.DB) *Service { return &Service{db: db} }

// Dashboard computes the lightweight platform-status payload.
type Dashboard struct {
	db                 *gorm.DB
	solo               solo.Records
	includeTokenTotals bool
}

// NewDashboard can omit token totals while continuing to report status and accounting.
func NewDashboard(db *gorm.DB, includeTokenTotals bool) *Dashboard {
	return &Dashboard{db: db, solo: solo.NewRecords(db), includeTokenTotals: includeTokenTotals}
}
