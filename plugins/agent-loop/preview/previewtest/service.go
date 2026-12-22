package previewtest

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/storage/blob"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview"
)

// New creates a Preview service using the existing test database owners.
func New(db *gorm.DB, mgr preview.Runtime, opts preview.Options) *preview.Service {
	opts.Sessions = conversation.NewRecords(db)
	return preview.New(db, mgr, opts)
}

// NewIssues uses the test database's blob store.
func NewIssues(db *gorm.DB, blobs blob.Store) *preview.Issues {
	return preview.NewIssues(db, blobs)
}
