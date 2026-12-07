package gateshare

import (
	"github.com/cocofhu/grasp/internal/run/shareview"
	implementation "github.com/cocofhu/grasp/internal/share/internal/links"
	"gorm.io/gorm"
)

func NewService(db *gorm.DB, audit AuditSink) *Service {
	owner := shareview.New(db)
	return implementation.NewService(db, implementation.RunReaders{Runs: owner, Gates: owner, Reviews: owner}, audit)
}
