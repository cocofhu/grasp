package previewtest

import (
	"github.com/cocofhu/grasp/internal/blob"
	"github.com/cocofhu/grasp/internal/preview"
	solo "github.com/cocofhu/grasp/internal/solo/api/storage"

	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"gorm.io/gorm"
)

// New creates a Preview service using the existing test database owners.
func New(db *gorm.DB, mgr *sandbox.Manager, opts preview.Options) *preview.Service {
	opts.Sandboxes = sandboxrecords.NewPreviewRecords(db, solo.NewRecords(db))
	return preview.New(db, mgr, opts)
}

// NewIssues uses the test database's blob store.
func NewIssues(db *gorm.DB, blobs blob.Store) *preview.Issues {
	return preview.NewIssues(db, blobs)
}
