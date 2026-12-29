package previewtest

import (
	"context"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	"github.com/cocofhu/grasp/plugins/preview"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// New creates a Preview service using the existing test database owners.
func New(db *gorm.DB, mgr preview.Runtime, opts preview.Options) *preview.Service {
	if opts.Sessions == nil {
		opts.Sessions = conversation.NewRecords(db)
	}
	if opts.Allocation == nil {
		opts.Allocation = Bindings(db).Allocation
	}
	return preview.New(db, mgr, opts)
}

func Bindings(db *gorm.DB) session.BindingLookup {
	return session.BindingLookup{
		ChatBinding: conversation.NewRecords(db).ChatBinding, Residents: sandboxrecords.NewRecords(db),
		CheckMembership: func(context.Context, string) error { return nil },
	}
}
