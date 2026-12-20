package previewtest

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/blob"
	conversation "github.com/cocofhu/grasp/internal/conversation/api/storage"
	"github.com/cocofhu/grasp/internal/gateway"
	"github.com/cocofhu/grasp/internal/preview"
)

// New creates a Preview service using the existing test database owners.
func New(db *gorm.DB, mgr *gateway.Manager, opts preview.Options) *preview.Service {
	opts.Sessions = conversation.NewRecords(db)
	return preview.New(db, mgr, opts)
}

// NewIssues uses the test database's blob store.
func NewIssues(db *gorm.DB, blobs blob.Store) *preview.Issues {
	return preview.NewIssues(db, blobs)
}
