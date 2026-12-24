package previewtest

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent-loop/preview"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

// New creates a Preview service using the existing test database owners.
func New(db *gorm.DB, mgr preview.Runtime, opts preview.Options) *preview.Service {
	if opts.Sessions == nil {
		opts.Sessions = conversation.NewRecords(db)
	}
	if opts.Residents == nil {
		opts.Residents = sandboxrecords.NewRecords(db)
	}
	return preview.New(db, mgr, opts)
}

// NewIssues uses the test database's blob store.
func NewIssues(db *gorm.DB, blobs blob.Store) *preview.Issues {
	return preview.NewIssues(db, blobs)
}
