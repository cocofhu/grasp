package reporting

import (
	"gorm.io/gorm"

	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
)

// Service reads token analytics, events and pricing for the installation.
type Service struct{ db *gorm.DB }

func New(db *gorm.DB) *Service { return &Service{db: db} }

// Dashboard computes the lightweight platform-status payload.
type Dashboard struct {
	db                 *gorm.DB
	conversation       conversation.Records
	includeTokenTotals bool
}

// NewDashboard can omit token totals while continuing to report status and accounting.
func NewDashboard(db *gorm.DB, includeTokenTotals bool) *Dashboard {
	return &Dashboard{db: db, conversation: conversation.NewRecords(db), includeTokenTotals: includeTokenTotals}
}
