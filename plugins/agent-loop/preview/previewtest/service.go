package previewtest

import (
	"context"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

// New creates a Preview service using the existing test database owners.
func New(db *gorm.DB, mgr preview.Runtime, opts preview.Options) *preview.Service {
	if opts.Allocation == nil {
		opts.Allocation = Bindings(db).Allocation
	}
	opts.PinPreview = conversation.NewRecords(db).PinPreview
	return preview.New(db, mgr, opts)
}

func Bindings(db *gorm.DB) session.BindingLookup {
	return session.BindingLookup{
		ChatBinding: conversation.NewRecords(db).ChatBinding, Residents: sandboxrecords.NewRecords(db),
		CheckMembership: func(context.Context, string) error { return nil },
	}
}

// NewIssues uses the test database's blob store.
func NewIssues(db *gorm.DB, blobs blob.Store) *preview.Issues {
	return preview.NewIssues(db, blobs)
}
