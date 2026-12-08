package previewtest

import (
	"github.com/cocofhu/grasp/internal/preview"
	"github.com/cocofhu/grasp/internal/run"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"gorm.io/gorm"
)

// New creates a Preview service using the existing test database owners.
func New(db *gorm.DB, mgr *sandbox.Manager, opts preview.Options) *preview.Service {
	opts.Runs = run.New(db)
	opts.Sandboxes = sandboxrecords.NewPreviewRecords(db)
	return preview.New(db, mgr, opts)
}
